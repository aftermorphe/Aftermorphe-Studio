// Package eleven talks to ElevenLabs: list voices, clone a voice from
// samples (Instant Voice Cloning, a paid-plan feature) and read text aloud.
package eleven

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"strings"
	"time"
)

// DefaultModel reads most languages, including Hindi and Bengali.
const DefaultModel = "eleven_multilingual_v2"

// MaxChars is the longest script Speak takes in one go.
const MaxChars = 5000

// ErrNoKey means the ElevenLabs key isn't set.
var ErrNoKey = errors.New("add your ElevenLabs API key in Connections → ElevenLabs")

// Client calls ElevenLabs.
type Client struct {
	Key  func() string
	Base string // default https://api.elevenlabs.io/v1
	HTTP *http.Client
}

// Enabled reports whether a key is set.
func (c *Client) Enabled() bool { return c != nil && c.Key != nil && strings.TrimSpace(c.Key()) != "" }

func (c *Client) base() string {
	if c.Base != "" {
		return strings.TrimRight(c.Base, "/")
	}
	return "https://api.elevenlabs.io/v1"
}

func (c *Client) client() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 3 * time.Minute}
}

func (c *Client) send(req *http.Request) ([]byte, string, error) {
	if !c.Enabled() {
		return nil, "", ErrNoKey
	}
	req.Header.Set("xi-api-key", strings.TrimSpace(c.Key()))
	resp, err := c.client().Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("couldn't reach ElevenLabs: %w", err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if resp.StatusCode/100 != 2 {
		var e struct {
			Detail any `json:"detail"`
		}
		_ = json.Unmarshal(b, &e)
		msg := ""
		switch d := e.Detail.(type) {
		case string:
			msg = d
		case map[string]any:
			msg, _ = d["message"].(string)
		}
		if msg == "" {
			msg = http.StatusText(resp.StatusCode)
		}
		if resp.StatusCode == http.StatusUnauthorized {
			return nil, "", errors.New("ElevenLabs refused the API key: check it in Connections → ElevenLabs (" + msg + ")")
		}
		return nil, "", errors.New("ElevenLabs: " + msg)
	}
	return b, resp.Header.Get("Content-Type"), nil
}

// Voice is one voice in the account's library.
type Voice struct {
	ID       string            `json:"id"`
	Name     string            `json:"name"`
	Category string            `json:"category"` // premade, cloned, generated, professional
	Labels   map[string]string `json:"labels,omitempty"`
	Preview  string            `json:"preview,omitempty"`
}

// Voices lists the account's voices: stock (premade) and its own.
func (c *Client) Voices(ctx context.Context) ([]Voice, error) {
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, c.base()+"/voices", nil)
	b, _, err := c.send(req)
	if err != nil {
		return nil, err
	}
	var r struct {
		Voices []struct {
			ID       string            `json:"voice_id"`
			Name     string            `json:"name"`
			Category string            `json:"category"`
			Labels   map[string]string `json:"labels"`
			Preview  string            `json:"preview_url"`
		} `json:"voices"`
	}
	if err := json.Unmarshal(b, &r); err != nil {
		return nil, errors.New("ElevenLabs sent a voice list Studio couldn't read")
	}
	out := make([]Voice, 0, len(r.Voices))
	for _, v := range r.Voices {
		out = append(out, Voice{ID: v.ID, Name: v.Name, Category: v.Category, Labels: v.Labels, Preview: v.Preview})
	}
	return out, nil
}

// Sample is an audio file to clone a voice from.
type Sample struct {
	Name string
	Mime string
	Data []byte
}

// Clone makes a new voice from samples (about 1–2 minutes of clean speech
// works best) and returns its id.
func (c *Client) Clone(ctx context.Context, name, description string, samples []Sample) (string, error) {
	if strings.TrimSpace(name) == "" || len(samples) == 0 {
		return "", errors.New("give the voice a name and at least one sample")
	}
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	_ = w.WriteField("name", name)
	if description != "" {
		_ = w.WriteField("description", description)
	}
	_ = w.WriteField("remove_background_noise", "true")
	for _, s := range samples {
		h := textproto.MIMEHeader{}
		h.Set("Content-Disposition", fmt.Sprintf(`form-data; name="files"; filename=%q`, strings.ReplaceAll(s.Name, `"`, "_")))
		h.Set("Content-Type", firstNonEmpty(s.Mime, "audio/mpeg"))
		p, _ := w.CreatePart(h)
		_, _ = p.Write(s.Data)
	}
	_ = w.Close()
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/voices/add", &buf)
	req.Header.Set("Content-Type", w.FormDataContentType())
	b, _, err := c.send(req)
	if err != nil {
		return "", err
	}
	var r struct {
		ID string `json:"voice_id"`
	}
	if json.Unmarshal(b, &r) != nil || r.ID == "" {
		return "", errors.New("ElevenLabs didn't return the new voice")
	}
	return r.ID, nil
}

// Speak reads text in a voice and returns MP3 audio.
func (c *Client) Speak(ctx context.Context, voiceID, text, model string) ([]byte, error) {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil, errors.New("the script is empty")
	}
	if len([]rune(text)) > MaxChars {
		return nil, fmt.Errorf("ElevenLabs reads up to %d characters at a time", MaxChars)
	}
	if voiceID == "" {
		return nil, errors.New("choose a voice")
	}
	if model == "" {
		model = DefaultModel
	}
	body, _ := json.Marshal(map[string]any{"text": text, "model_id": model})
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.base()+"/text-to-speech/"+url.PathEscape(voiceID)+"?output_format=mp3_44100_128", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "audio/mpeg")
	b, ct, err := c.send(req)
	if err != nil {
		return nil, err
	}
	if !strings.HasPrefix(ct, "audio/") || len(b) < 100 {
		return nil, errors.New("ElevenLabs didn't send audio back")
	}
	return b, nil
}

func firstNonEmpty(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
