package imagegen

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"sync"
	"time"
)

// PartialSteps is how many in-progress previews OpenAI sends per image while
// it draws (0–3). Each preview adds a few output tokens to the cost.
const PartialSteps = 2

// Progress is called while images are made: Started when OpenAI accepts the
// request for a variation, Partial with a blurry preview, Done with the final
// image. Calls can come from several goroutines at once.
type Progress interface {
	Started(variation int)
	Partial(variation, step int, jpeg []byte)
	Done(variation int)
}

// GenerateStream is Generate with live previews: each variation is its own
// streamed request (n=1), run in parallel, so each tile fills in on its own.
// If streaming fails before anything arrives, it falls back to Generate.
func (c *Client) GenerateStream(ctx context.Context, r Request, p Progress) (Result, error) {
	if !c.Enabled() {
		return Result{}, ErrDisabled
	}
	if r.Model == "" {
		r.Model = c.Model("flare")
	}
	if err := r.Validate(); err != nil {
		return Result{}, err
	}
	type one struct {
		img   Image
		usage Usage
		size  string
		err   error
	}
	outs := make([]one, r.N)
	var wg sync.WaitGroup
	for i := 0; i < r.N; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			req := r
			req.N = 1
			img, u, size, err := c.streamOne(ctx, req, i, p)
			outs[i] = one{img, u, size, err}
		}(i)
	}
	wg.Wait()

	res := Result{Model: r.Model, Size: r.Size, Quality: r.Quality}
	var firstErr error
	for _, o := range outs {
		if o.err != nil {
			if firstErr == nil {
				firstErr = o.err
			}
			continue
		}
		res.Images = append(res.Images, o.img)
		res.Usage.TextIn += o.usage.TextIn
		res.Usage.ImageIn += o.usage.ImageIn
		res.Usage.Output += o.usage.Output
		res.Size = o.size
	}
	if len(res.Images) == 0 {
		var se *streamUnsupported
		if errors.As(firstErr, &se) {
			return c.Generate(ctx, r) // the model or account can't stream: plain request
		}
		return Result{}, firstErr
	}
	// Some variations failed but others were made (and paid for): keep those.
	res.CostUSD = res.Usage.Cost(r.Model)
	return res, nil
}

// streamUnsupported means OpenAI refused the streaming parameters themselves.
type streamUnsupported struct{ msg string }

func (e *streamUnsupported) Error() string { return e.msg }

func (c *Client) streamOne(ctx context.Context, r Request, idx int, p Progress) (Image, Usage, string, error) {
	img, u, err := c.streamReq(ctx, r, idx, p)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusBadRequest {
		m := strings.ToLower(ae.Message)
		switch {
		case strings.Contains(m, "size"):
			if std := standardSize(r.Size); std != r.Size {
				r.Size = std
				img, u, err = c.streamReq(ctx, r, idx, p)
			}
		case strings.Contains(m, "stream") || strings.Contains(m, "partial"):
			return Image{}, Usage{}, r.Size, &streamUnsupported{ae.Message}
		}
	}
	return img, u, r.Size, err
}

type streamEvent struct {
	Type    string `json:"type"`
	B64     string `json:"b64_json"`
	Index   int    `json:"partial_image_index"`
	Message string `json:"message"`
	Usage   *struct {
		InputTokens  int `json:"input_tokens"`
		OutputTokens int `json:"output_tokens"`
		Details      struct {
			Image int `json:"image_tokens"`
			Text  int `json:"text_tokens"`
		} `json:"input_tokens_details"`
	} `json:"usage"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
}

func (c *Client) streamReq(ctx context.Context, r Request, idx int, p Progress) (Image, Usage, error) {
	base := c.Base
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 4 * time.Minute}
	}
	fields := map[string]string{"model": r.Model, "prompt": r.Prompt, "n": "1", "size": r.Size, "quality": r.Quality,
		"output_format": "jpeg", "output_compression": "92", "stream": "true", "partial_images": strconv.Itoa(PartialSteps)}
	var body bytes.Buffer
	var ctype, endpoint string
	if len(r.Images) == 0 {
		endpoint = base + "/images/generations"
		b, _ := json.Marshal(map[string]any{"model": r.Model, "prompt": r.Prompt, "n": 1, "size": r.Size, "quality": r.Quality,
			"output_format": "jpeg", "output_compression": 92, "stream": true, "partial_images": PartialSteps})
		body.Write(b)
		ctype = "application/json"
	} else {
		endpoint = base + "/images/edits"
		w := multipart.NewWriter(&body)
		for k, v := range fields {
			_ = w.WriteField(k, v)
		}
		for i, in := range r.Images {
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image[]"; filename=%q`, safeName(fmt.Sprintf("image-%d%s", i+1, ext(in.Type)))))
			h.Set("Content-Type", in.Type)
			part, err := w.CreatePart(h)
			if err != nil {
				return Image{}, Usage{}, err
			}
			if _, err := part.Write(in.Data); err != nil {
				return Image{}, Usage{}, err
			}
		}
		if err := w.Close(); err != nil {
			return Image{}, Usage{}, err
		}
		ctype = w.FormDataContentType()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, &body)
	if err != nil {
		return Image{}, Usage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key())
	req.Header.Set("Content-Type", ctype)
	req.Header.Set("Accept", "text/event-stream")
	res, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return Image{}, Usage{}, errors.New("OpenAI took too long. Try fewer images or a lower quality")
		}
		return Image{}, Usage{}, fmt.Errorf("openai: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		var e apiResp
		_ = json.NewDecoder(res.Body).Decode(&e)
		msg := res.Status
		if e.Error != nil && e.Error.Message != "" {
			msg = e.Error.Message
		}
		return Image{}, Usage{}, &APIError{Status: res.StatusCode, Message: msg}
	}
	if p != nil {
		p.Started(idx)
	}
	// Server-sent events: "data: {json}" lines. Images are large, so allow long lines.
	sc := bufio.NewScanner(res.Body)
	sc.Buffer(make([]byte, 1<<20), 64<<20)
	var final Image
	var usage Usage
	for sc.Scan() {
		line := sc.Bytes()
		if !bytes.HasPrefix(line, []byte("data:")) {
			continue
		}
		data := bytes.TrimSpace(line[5:])
		if len(data) == 0 || string(data) == "[DONE]" {
			continue
		}
		var ev streamEvent
		if json.Unmarshal(data, &ev) != nil {
			continue
		}
		switch {
		case ev.Error != nil:
			return Image{}, Usage{}, &APIError{Status: http.StatusBadGateway, Message: ev.Error.Message}
		case strings.HasSuffix(ev.Type, ".partial_image"):
			if b, err := base64.StdEncoding.DecodeString(ev.B64); err == nil && p != nil {
				p.Partial(idx, ev.Index+1, b)
			}
		case strings.HasSuffix(ev.Type, ".completed"):
			b, err := base64.StdEncoding.DecodeString(ev.B64)
			if err != nil || len(b) == 0 {
				return Image{}, Usage{}, errors.New("OpenAI returned an unreadable image")
			}
			t := SniffType(b)
			if t == "" {
				t = "image/jpeg"
			}
			final = Image{Data: b, Type: t}
			if u := ev.Usage; u != nil {
				usage = Usage{TextIn: u.Details.Text, ImageIn: u.Details.Image, Output: u.OutputTokens}
				if usage.TextIn+usage.ImageIn == 0 {
					usage.TextIn = u.InputTokens
				}
			}
		}
	}
	if err := sc.Err(); err != nil {
		if ctx.Err() != nil {
			return Image{}, Usage{}, errors.New("OpenAI took too long. Try fewer images or a lower quality")
		}
		return Image{}, Usage{}, fmt.Errorf("openai stream: %w", err)
	}
	if len(final.Data) == 0 {
		return Image{}, Usage{}, errors.New("OpenAI ended the stream without an image")
	}
	if p != nil {
		p.Done(idx)
	}
	return final, usage, nil
}
