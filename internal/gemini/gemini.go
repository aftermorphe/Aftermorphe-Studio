// Package gemini calls Google's Gemini API for Studio's helper jobs around a
// post: reading images and writing text (captions, reviews), answers
// grounded in Google Search, voiceovers (text-to-speech) and embeddings for
// search by meaning. It sticks to models the free tier offers. The key stays
// on the server. Only the standard library is used.
package gemini

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"time"
)

// Models, first choice first. When Google refuses a model (gone, renamed or
// not on this key's tier) the next one is tried.
var (
	TextModels   = []string{"gemini-3.5-flash", "gemini-2.5-flash"}
	SearchModels = []string{"gemini-2.5-flash", "gemini-2.5-flash-lite"} // Search grounding is free only on these
	TTSModels    = []string{"gemini-3.1-flash-tts-preview", "gemini-2.5-flash-preview-tts"}
	EmbedModel   = "gemini-embedding-001"
	EmbedDims    = 768
)

// Voices are the prebuilt voices, with Google's one-word style for each.
var Voices = [][2]string{
	{"Kore", "Firm"}, {"Puck", "Upbeat"}, {"Charon", "Informative"}, {"Zephyr", "Bright"}, {"Fenrir", "Excitable"},
	{"Leda", "Youthful"}, {"Orus", "Firm"}, {"Aoede", "Breezy"}, {"Callirrhoe", "Easy-going"}, {"Autonoe", "Bright"},
	{"Enceladus", "Breathy"}, {"Iapetus", "Clear"}, {"Umbriel", "Easy-going"}, {"Algieba", "Smooth"}, {"Despina", "Smooth"},
	{"Erinome", "Clear"}, {"Algenib", "Gravelly"}, {"Rasalgethi", "Informative"}, {"Laomedeia", "Upbeat"}, {"Achernar", "Soft"},
	{"Alnilam", "Firm"}, {"Schedar", "Even"}, {"Gacrux", "Mature"}, {"Pulcherrima", "Forward"}, {"Achird", "Friendly"},
	{"Zubenelgenubi", "Casual"}, {"Vindemiatrix", "Gentle"}, {"Sadachbia", "Lively"}, {"Sadaltager", "Knowledgeable"}, {"Sulafat", "Warm"},
}

// ValidVoice reports whether v is a prebuilt voice, and returns its spelling.
func ValidVoice(v string) (string, bool) {
	for _, x := range Voices {
		if strings.EqualFold(x[0], v) {
			return x[0], true
		}
	}
	return "", false
}

// ErrNoKey means no Gemini API key is set.
var ErrNoKey = errors.New("add a Gemini API key in Connections → API keys → Google AI first")

// APIError is an error answer from Google.
type APIError struct {
	Status  int
	Code    string // e.g. RESOURCE_EXHAUSTED
	Message string
}

func (e *APIError) Error() string {
	switch {
	case e.Status == http.StatusTooManyRequests || e.Code == "RESOURCE_EXHAUSTED":
		return "Gemini's free-tier limit is used up for now. Try again in a minute, or tomorrow if the daily limit is reached (it resets at 1:30 pm India time)."
	case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden || e.Code == "PERMISSION_DENIED":
		return "Google refused the Gemini key: " + e.Message
	}
	return "Gemini said: " + e.Message
}

// retryable: try the next model in the list.
func (e *APIError) retryable() bool {
	return e.Status == http.StatusNotFound || e.Code == "NOT_FOUND" ||
		(e.Status == http.StatusBadRequest && (strings.Contains(strings.ToLower(e.Message), "not supported") || strings.Contains(strings.ToLower(e.Message), "is not found"))) ||
		(e.Status == http.StatusTooManyRequests && !strings.Contains(strings.ToLower(e.Message), "per day"))
}

// Client is a minimal Gemini API client.
type Client struct {
	KeyFunc func() string
	Base    string // tests only; default https://generativelanguage.googleapis.com/v1beta
	HTTP    *http.Client
}

// Enabled reports whether a key is set.
func (c *Client) Enabled() bool { return c != nil && c.KeyFunc != nil && c.KeyFunc() != "" }

// Part is a piece of a request: text or inline media.
type Part struct {
	Text string
	Mime string
	Data []byte
}

// Text is a text part.
func Text(s string) Part { return Part{Text: s} }

// Media is an image, audio or video part.
func Media(mime string, b []byte) Part { return Part{Mime: mime, Data: b} }

// Ask is one text request.
type Ask struct {
	System string
	Parts  []Part
	JSON   bool // ask for a JSON answer
	Search bool // ground the answer in Google Search (Gemini 2.5 Flash, free up to 500 a day)
	MaxOut int
	Model  string // use only this model; empty: the free text models in order
}

// Answer is a text answer.
type Answer struct {
	Text    string
	Model   string
	Sources []Source // web pages Google Search used, when Search was on
}

// Source is a page an answer was grounded in.
type Source struct {
	Title string `json:"title"`
	URL   string `json:"url"`
}

type gPart struct {
	Text       string `json:"text,omitempty"`
	InlineData *struct {
		MimeType string `json:"mimeType"`
		Data     string `json:"data"`
	} `json:"inlineData,omitempty"`
}

type gResp struct {
	Candidates []struct {
		Content struct {
			Parts []gPart `json:"parts"`
		} `json:"content"`
		FinishReason      string `json:"finishReason"`
		GroundingMetadata *struct {
			Chunks []struct {
				Web *struct {
					URI   string `json:"uri"`
					Title string `json:"title"`
				} `json:"web"`
			} `json:"groundingChunks"`
		} `json:"groundingMetadata"`
	} `json:"candidates"`
	PromptFeedback *struct {
		BlockReason string `json:"blockReason"`
	} `json:"promptFeedback"`
	Error *struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Status  string `json:"status"`
	} `json:"error"`
}

func parts(ps []Part) []map[string]any {
	var out []map[string]any
	for _, p := range ps {
		if len(p.Data) > 0 {
			out = append(out, map[string]any{"inlineData": map[string]string{"mimeType": p.Mime, "data": base64.StdEncoding.EncodeToString(p.Data)}})
		} else if p.Text != "" {
			out = append(out, map[string]any{"text": p.Text})
		}
	}
	return out
}

// Generate answers a text request, trying the models in order.
func (c *Client) Generate(ctx context.Context, a Ask) (Answer, error) {
	if !c.Enabled() {
		return Answer{}, ErrNoKey
	}
	body := map[string]any{"contents": []map[string]any{{"role": "user", "parts": parts(a.Parts)}}}
	if a.System != "" {
		body["systemInstruction"] = map[string]any{"parts": []map[string]string{{"text": a.System}}}
	}
	gc := map[string]any{}
	if a.MaxOut > 0 {
		gc["maxOutputTokens"] = a.MaxOut
	}
	if a.JSON && !a.Search { // Search grounding can't be combined with a JSON answer
		gc["responseMimeType"] = "application/json"
	}
	if len(gc) > 0 {
		body["generationConfig"] = gc
	}
	models := TextModels
	if a.Search {
		body["tools"] = []map[string]any{{"google_search": map[string]any{}}}
		models = SearchModels
	}
	if a.Model != "" {
		models = []string{a.Model}
	}
	var last error
	for _, m := range models {
		var r gResp
		err := c.call(ctx, m+":generateContent", body, &r, 90*time.Second)
		if err != nil {
			var ae *APIError
			if errors.As(err, &ae) && ae.retryable() {
				last = err
				continue
			}
			return Answer{}, err
		}
		if r.PromptFeedback != nil && r.PromptFeedback.BlockReason != "" {
			return Answer{}, fmt.Errorf("Gemini declined to answer (%s)", strings.ToLower(r.PromptFeedback.BlockReason))
		}
		ans := Answer{Model: m}
		for _, cd := range r.Candidates {
			for _, p := range cd.Content.Parts {
				ans.Text += p.Text
			}
			if cd.GroundingMetadata != nil {
				for _, ch := range cd.GroundingMetadata.Chunks {
					if ch.Web != nil && ch.Web.URI != "" && len(ans.Sources) < 8 {
						ans.Sources = append(ans.Sources, Source{Title: ch.Web.Title, URL: ch.Web.URI})
					}
				}
			}
			break
		}
		if strings.TrimSpace(ans.Text) == "" {
			return Answer{}, errors.New("Gemini returned an empty answer")
		}
		return ans, nil
	}
	if last == nil {
		last = errors.New("no Gemini model answered")
	}
	return Answer{}, last
}

// JSONOut pulls the JSON object out of an answer (models sometimes wrap it
// in ``` fences or add a line before it) and decodes it into v.
func JSONOut(text string, v any) error {
	s := strings.TrimSpace(text)
	if i := strings.IndexAny(s, "{["); i > 0 {
		s = s[i:]
	}
	if j := strings.LastIndexAny(s, "}]"); j >= 0 && j < len(s)-1 {
		s = s[:j+1]
	}
	if err := json.Unmarshal([]byte(s), v); err != nil {
		return errors.New("Gemini's answer wasn't in the expected shape; try again")
	}
	return nil
}

// Speech is a voiceover as a WAV file.
type Speech struct {
	WAV     []byte
	Seconds float64
	Model   string
}

// MaxSpeechChars is the longest script Speak takes.
const MaxSpeechChars = 4000

// Speak reads text aloud in a prebuilt voice. style is an optional
// direction ("warm and upbeat, like a launch ad").
func (c *Client) Speak(ctx context.Context, text, voice, style string) (Speech, error) {
	if !c.Enabled() {
		return Speech{}, ErrNoKey
	}
	text = strings.TrimSpace(text)
	if text == "" {
		return Speech{}, errors.New("the script is empty")
	}
	if len([]rune(text)) > MaxSpeechChars {
		return Speech{}, fmt.Errorf("keep the script under %d characters", MaxSpeechChars)
	}
	v, ok := ValidVoice(voice)
	if !ok {
		v = "Kore"
	}
	prompt := text
	if s := strings.TrimSpace(style); s != "" {
		prompt = "Say this " + strings.TrimSuffix(s, ":") + ":\n" + text
	}
	body := map[string]any{
		"contents": []map[string]any{{"role": "user", "parts": []map[string]string{{"text": prompt}}}},
		"generationConfig": map[string]any{
			"responseModalities": []string{"AUDIO"},
			"speechConfig":       map[string]any{"voiceConfig": map[string]any{"prebuiltVoiceConfig": map[string]string{"voiceName": v}}},
		},
	}
	var last error
	for _, m := range TTSModels {
		var r gResp
		err := c.call(ctx, m+":generateContent", body, &r, 3*time.Minute)
		if err != nil {
			var ae *APIError
			if errors.As(err, &ae) && ae.retryable() {
				last = err
				continue
			}
			return Speech{}, err
		}
		for _, cd := range r.Candidates {
			for _, p := range cd.Content.Parts {
				if p.InlineData == nil || p.InlineData.Data == "" {
					continue
				}
				raw, err := base64.StdEncoding.DecodeString(p.InlineData.Data)
				if err != nil || len(raw) == 0 {
					continue
				}
				return toWAV(raw, p.InlineData.MimeType, m)
			}
		}
		return Speech{}, errors.New("Gemini returned no audio")
	}
	if last == nil {
		last = errors.New("no Gemini voice model answered")
	}
	return Speech{}, last
}

// toWAV wraps raw 16-bit PCM in a WAV header; a WAV answer is kept as it is.
func toWAV(b []byte, mime, model string) (Speech, error) {
	if bytes.HasPrefix(b, []byte("RIFF")) {
		sec := 0.0
		if len(b) > 44 {
			sec = float64(len(b)-44) / (24000 * 2)
		}
		return Speech{WAV: b, Seconds: math.Round(sec*10) / 10, Model: model}, nil
	}
	rate := 24000
	if i := strings.Index(mime, "rate="); i >= 0 {
		var r int
		if _, err := fmt.Sscanf(mime[i+5:], "%d", &r); err == nil && r >= 8000 && r <= 96000 {
			rate = r
		}
	}
	if len(b) > math.MaxUint32-44 {
		return Speech{}, errors.New("speech too long")
	}
	n := uint32(len(b)) // #nosec G115 -- checked against MaxUint32 above
	var h bytes.Buffer
	w := func(v any) { _ = binary.Write(&h, binary.LittleEndian, v) }
	h.WriteString("RIFF")
	w(36 + n)
	h.WriteString("WAVEfmt ")
	w(uint32(16))
	w(uint16(1)) // PCM
	w(uint16(1)) // mono
	w(uint32(rate))
	w(uint32(rate * 2))
	w(uint16(2))
	w(uint16(16))
	h.WriteString("data")
	w(n)
	h.Write(b)
	return Speech{WAV: h.Bytes(), Seconds: math.Round(float64(len(b))/float64(rate*2)*10) / 10, Model: model}, nil
}

// Embed turns texts into unit vectors for search by meaning. query marks the
// texts as search queries (otherwise they're the documents searched).
func (c *Client) Embed(ctx context.Context, texts []string, query bool) ([][]float32, error) {
	if !c.Enabled() {
		return nil, ErrNoKey
	}
	task := "RETRIEVAL_DOCUMENT"
	if query {
		task = "RETRIEVAL_QUERY"
	}
	out := make([][]float32, 0, len(texts))
	for start := 0; start < len(texts); start += 100 {
		end := min(start+100, len(texts))
		var reqs []map[string]any
		for _, t := range texts[start:end] {
			if r := []rune(t); len(r) > 6000 {
				t = string(r[:6000])
			}
			if strings.TrimSpace(t) == "" {
				t = "(empty)"
			}
			reqs = append(reqs, map[string]any{"model": "models/" + EmbedModel, "content": map[string]any{"parts": []map[string]string{{"text": t}}},
				"taskType": task, "outputDimensionality": EmbedDims})
		}
		var r struct {
			Embeddings []struct {
				Values []float32 `json:"values"`
			} `json:"embeddings"`
		}
		if err := c.call(ctx, EmbedModel+":batchEmbedContents", map[string]any{"requests": reqs}, &r, 60*time.Second); err != nil {
			return nil, err
		}
		if len(r.Embeddings) != end-start {
			return nil, errors.New("Gemini returned the wrong number of embeddings")
		}
		for _, e := range r.Embeddings {
			out = append(out, normalize(e.Values))
		}
	}
	return out, nil
}

func normalize(v []float32) []float32 {
	var s float64
	for _, x := range v {
		s += float64(x) * float64(x)
	}
	if s == 0 {
		return v
	}
	n := float32(1 / math.Sqrt(s))
	out := make([]float32, len(v))
	for i, x := range v {
		out[i] = x * n
	}
	return out
}

// Cosine is the similarity of two unit vectors.
func Cosine(a, b []float32) float64 {
	var s float64
	for i := 0; i < len(a) && i < len(b); i++ {
		s += float64(a[i]) * float64(b[i])
	}
	return s
}

func (c *Client) call(ctx context.Context, path string, body any, out any, timeout time.Duration) error {
	base := c.Base
	if base == "" {
		base = "https://generativelanguage.googleapis.com/v1beta"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/models/"+path, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("x-goog-api-key", c.KeyFunc())
	req.Header.Set("Content-Type", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		if errors.Is(err, context.DeadlineExceeded) || errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return errors.New("Gemini took too long to answer; try again")
		}
		return fmt.Errorf("couldn't reach Gemini: %w", err)
	}
	defer res.Body.Close()
	data, err := io.ReadAll(io.LimitReader(res.Body, 64<<20))
	if err != nil {
		return fmt.Errorf("couldn't read Gemini's answer: %w", err)
	}
	if res.StatusCode != http.StatusOK {
		var e gResp
		_ = json.Unmarshal(data, &e)
		ae := &APIError{Status: res.StatusCode, Message: res.Status}
		if e.Error != nil {
			ae.Code, ae.Message = e.Error.Status, e.Error.Message
		}
		return ae
	}
	if err := json.Unmarshal(data, out); err != nil {
		return errors.New("couldn't read Gemini's answer")
	}
	return nil
}
