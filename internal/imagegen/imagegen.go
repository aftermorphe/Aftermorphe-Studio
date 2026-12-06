// Package imagegen calls OpenAI's Image API (GPT Image 2.6 Flare and
// Sunburst) to generate and edit campaign images. The API key stays on the
// server. Only the standard library is used.
package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"strconv"
	"strings"
	"time"
)

// Default models. Flare is the fast one for drafts, Sunburst the precise one
// for finals. Override with OPENAI_IMAGE_DRAFT_MODEL / OPENAI_IMAGE_FINAL_MODEL.
const (
	DefaultDraftModel = "gpt-image-2.6-flare"
	DefaultFinalModel = "gpt-image-2.6-sunburst"
	DefaultGPT2Model  = "gpt-image-2"
)

// Limits on one request.
const (
	MaxImages   = 4        // outputs per request
	MaxInputs   = 10       // product + up to 8 references (or source + product); the API takes up to 16
	MaxInputLen = 10 << 20 // bytes per input image
)

// ErrDisabled means no API key is configured.
var ErrDisabled = errors.New("image generation is off: set OPENAI_API_KEY on the server")

// Qualities the API accepts for GPT image models.
var Qualities = []string{"low", "medium", "high", "xhigh", "max", "auto"}

// Aspects maps the aspect ratios Studio offers to request sizes. Sizes are
// multiples of 16 near 1 megapixel; if the API refuses a size the client
// retries once with the nearest standard size.
var Aspects = map[string]string{
	"1:1":  "1024x1024",
	"4:5":  "1024x1280",
	"2:3":  "1024x1536",
	"9:16": "1024x1824",
	"3:2":  "1536x1024",
	"16:9": "1824x1024",
}

// SizeFor returns the request size for an aspect ratio ("4:5"); unknown
// ratios get the square size.
func SizeFor(aspect string) string {
	if s, ok := Aspects[strings.TrimSpace(aspect)]; ok {
		return s
	}
	return Aspects["1:1"]
}

// standardSize is the fallback when a custom size is refused.
func standardSize(size string) string {
	w, h, ok := parseSize(size)
	switch {
	case !ok || w == h:
		return "1024x1024"
	case h > w:
		return "1024x1536"
	default:
		return "1536x1024"
	}
}

func parseSize(s string) (int, int, bool) {
	a, b, ok := strings.Cut(s, "x")
	if !ok {
		return 0, 0, false
	}
	w, err1 := strconv.Atoi(a)
	h, err2 := strconv.Atoi(b)
	return w, h, err1 == nil && err2 == nil && w > 0 && h > 0
}

// Prices are USD per million tokens.
type Prices struct{ TextIn, ImageIn, Output float64 }

// PricesFor returns the standard-tier token prices for a model. GPT Image
// 2.6 Flare and Sunburst cost the same per token (OpenAI pricing page,
// December 2026): text input $5, image input $8, image output $30 per 1M.
// Unknown models use the same figures, so their costs are estimates.
func PricesFor(model string) Prices { return Prices{TextIn: 5, ImageIn: 8, Output: 30} }

// Usage is what OpenAI reports for one request.
type Usage struct {
	TextIn  int `json:"text_input_tokens"`
	ImageIn int `json:"image_input_tokens"`
	Output  int `json:"output_tokens"`
}

// Cost in USD, rounded to a hundredth of a cent.
func (u Usage) Cost(model string) float64 {
	p := PricesFor(model)
	c := (float64(u.TextIn)*p.TextIn + float64(u.ImageIn)*p.ImageIn + float64(u.Output)*p.Output) / 1e6
	return math.Round(c*1e4) / 1e4
}

// Input is an image sent to the model: the product photo, a reference, or
// the image being edited. The first input is the one the prompt calls Image 1.
type Input struct {
	Name string
	Type string // image/png, image/jpeg or image/webp
	Data []byte
}

// Request is one generation or edit. With no Images it is a text-to-image
// generation; with Images it goes to the edits endpoint.
type Request struct {
	Model   string
	Prompt  string
	N       int
	Size    string
	Quality string
	Images  []Input
}

// Image is one output, JPEG bytes.
type Image struct {
	Data []byte
	Type string
}

// Result of a request.
type Result struct {
	Images  []Image
	Usage   Usage
	Model   string
	Size    string // the size actually used
	Quality string
	CostUSD float64
}

// Client is a minimal OpenAI Images API client.
type Client struct {
	Key string
	// KeyFunc, when set, supplies the key (e.g. from Studio's Integrations
	// page); Key is the fallback.
	KeyFunc    func() string
	DraftModel string
	FinalModel string
	GPT2Model  string // the earlier GPT Image 2 model, offered as a third option
	// DirectorModel runs a skill as creative director (Responses API).
	DirectorModel string
	Base          string // tests only; default https://api.openai.com/v1
	HTTP          *http.Client
}

// Enabled reports whether a key is configured.
func (c *Client) Enabled() bool { return c != nil && c.key() != "" }

func (c *Client) key() string {
	if c.KeyFunc != nil {
		if k := c.KeyFunc(); k != "" {
			return k
		}
	}
	return c.Key
}

// Model returns the model for a tier: "sunburst" (or "final") gives the final
// model, "gpt2" GPT Image 2, anything else the draft model.
func (c *Client) Model(tier string) string {
	t := strings.ToLower(strings.TrimSpace(tier))
	if t == "gpt2" || t == "gpt-image-2" {
		if c.GPT2Model != "" {
			return c.GPT2Model
		}
		return DefaultGPT2Model
	}
	if t == "sunburst" || t == "final" {
		if c.FinalModel != "" {
			return c.FinalModel
		}
		return DefaultFinalModel
	}
	if c.DraftModel != "" {
		return c.DraftModel
	}
	return DefaultDraftModel
}

// IsFinal reports whether model is the final (Sunburst) tier.
func (c *Client) IsFinal(model string) bool { return model == c.Model("sunburst") }

// APIError is an error answer from OpenAI.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return "OpenAI said: " + e.Message }

// Validate checks a request before anything is sent.
func (r *Request) Validate() error {
	if strings.TrimSpace(r.Prompt) == "" {
		return errors.New("the prompt is empty")
	}
	if len([]rune(r.Prompt)) > 32000 {
		return errors.New("the prompt is too long")
	}
	if r.N == 0 {
		r.N = 1
	}
	if r.N < 1 || r.N > MaxImages {
		return fmt.Errorf("ask for 1 to %d images", MaxImages)
	}
	if r.Quality == "" {
		r.Quality = "medium"
	}
	if !contains(Qualities, r.Quality) {
		return fmt.Errorf("quality must be one of %s", strings.Join(Qualities, ", "))
	}
	if r.Size == "" {
		r.Size = Aspects["1:1"]
	}
	if _, _, ok := parseSize(r.Size); !ok && r.Size != "auto" {
		return errors.New("size must look like 1024x1280")
	}
	if len(r.Images) > MaxInputs {
		return fmt.Errorf("send at most %d input images", MaxInputs)
	}
	for i, in := range r.Images {
		if len(in.Data) == 0 {
			return fmt.Errorf("input image %d is empty", i+1)
		}
		if len(in.Data) > MaxInputLen {
			return fmt.Errorf("input image %d is larger than 10 MB", i+1)
		}
		t := SniffType(in.Data)
		if t == "" {
			return fmt.Errorf("input image %d isn't a PNG, JPEG or WebP", i+1)
		}
		r.Images[i].Type = t
	}
	return nil
}

// SniffType returns the image's MIME type, or "" when it isn't PNG, JPEG or WebP.
func SniffType(b []byte) string {
	switch t := http.DetectContentType(b); t {
	case "image/png", "image/jpeg", "image/webp":
		return t
	}
	return ""
}

// Generate runs one request. It retries once with a standard size when the
// API refuses a custom size.
func (c *Client) Generate(ctx context.Context, r Request) (Result, error) {
	if !c.Enabled() {
		return Result{}, ErrDisabled
	}
	if r.Model == "" {
		r.Model = c.Model("flare")
	}
	if err := r.Validate(); err != nil {
		return Result{}, err
	}
	res, err := c.do(ctx, r)
	var ae *APIError
	if errors.As(err, &ae) && ae.Status == http.StatusBadRequest && strings.Contains(strings.ToLower(ae.Message), "size") {
		if std := standardSize(r.Size); std != r.Size {
			r.Size = std
			res, err = c.do(ctx, r)
		}
	}
	return res, err
}

type apiResp struct {
	Data []struct {
		B64 string `json:"b64_json"`
	} `json:"data"`
	Usage struct {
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

func (c *Client) do(ctx context.Context, r Request) (Result, error) {
	base := c.Base
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 4 * time.Minute}
	}
	var body io.Reader
	var ctype, endpoint string
	if len(r.Images) == 0 {
		endpoint = base + "/images/generations"
		b, _ := json.Marshal(map[string]any{"model": r.Model, "prompt": r.Prompt, "n": r.N, "size": r.Size, "quality": r.Quality, "output_format": "jpeg", "output_compression": 92})
		body, ctype = bytes.NewReader(b), "application/json"
	} else {
		endpoint = base + "/images/edits"
		var buf bytes.Buffer
		w := multipart.NewWriter(&buf)
		for k, v := range map[string]string{"model": r.Model, "prompt": r.Prompt, "n": strconv.Itoa(r.N), "size": r.Size, "quality": r.Quality, "output_format": "jpeg", "output_compression": "92"} {
			_ = w.WriteField(k, v)
		}
		for i, in := range r.Images {
			name := in.Name
			if name == "" {
				name = fmt.Sprintf("image-%d%s", i+1, ext(in.Type))
			}
			h := textproto.MIMEHeader{}
			h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="image[]"; filename=%q`, safeName(name)))
			h.Set("Content-Type", in.Type)
			p, err := w.CreatePart(h)
			if err != nil {
				return Result{}, err
			}
			if _, err := p.Write(in.Data); err != nil {
				return Result{}, err
			}
		}
		if err := w.Close(); err != nil {
			return Result{}, err
		}
		body, ctype = &buf, w.FormDataContentType()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, body)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key())
	req.Header.Set("Content-Type", ctype)
	res, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return Result{}, errors.New("OpenAI took too long. Try fewer images or a lower quality")
		}
		return Result{}, fmt.Errorf("openai: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 200<<20))
	if err != nil {
		return Result{}, fmt.Errorf("openai: %w", err)
	}
	var out apiResp
	_ = json.Unmarshal(data, &out)
	if res.StatusCode != http.StatusOK {
		msg := res.Status
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return Result{}, &APIError{Status: res.StatusCode, Message: msg}
	}
	result := Result{Model: r.Model, Size: r.Size, Quality: r.Quality}
	for _, d := range out.Data {
		b, err := base64.StdEncoding.DecodeString(d.B64)
		if err != nil || len(b) == 0 {
			continue
		}
		t := SniffType(b)
		if t == "" {
			t = "image/jpeg"
		}
		result.Images = append(result.Images, Image{Data: b, Type: t})
	}
	if len(result.Images) == 0 {
		return Result{}, errors.New("OpenAI returned no images")
	}
	u := out.Usage
	result.Usage = Usage{TextIn: u.Details.Text, ImageIn: u.Details.Image, Output: u.OutputTokens}
	if result.Usage.TextIn+result.Usage.ImageIn == 0 {
		result.Usage.TextIn = u.InputTokens // no breakdown given: count it all as text
	}
	result.CostUSD = result.Usage.Cost(r.Model)
	return result, nil
}

func ext(t string) string {
	switch t {
	case "image/png":
		return ".png"
	case "image/webp":
		return ".webp"
	}
	return ".jpg"
}

// Ext returns a file extension for an image type.
func Ext(t string) string { return ext(t) }

func safeName(s string) string {
	return strings.Map(func(r rune) rune {
		if r < 32 || r == '"' || r == '\\' || r > 126 {
			return '_'
		}
		return r
	}, s)
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
