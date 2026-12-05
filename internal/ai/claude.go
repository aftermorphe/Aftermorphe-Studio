// Package ai calls the Anthropic Messages API for Studio's Claude features
// (qualifying a lead, and reading a pasted DM or email into lead fields).
// The API key stays on the server and is never sent to the browser.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// Client is a minimal Anthropic Messages API client.
type Client struct {
	Key   string
	Model string
	Base  string // empty for the real API; tests override
	HTTP  *http.Client
}

// ErrDisabled means no API key is configured.
var ErrDisabled = errors.New("Claude features are off: set ANTHROPIC_API_KEY")

// Enabled reports whether a key is configured.
func (c *Client) Enabled() bool { return c != nil && c.Key != "" }

// Text sends one prompt and returns Claude's text reply, with up to maxTokens
// of output and the given timeout.
func (c *Client) Text(ctx context.Context, system, prompt string, maxTokens int, timeout time.Duration) (string, error) {
	if !c.Enabled() {
		return "", ErrDisabled
	}
	base := c.Base
	if base == "" {
		base = "https://api.anthropic.com"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	body, _ := json.Marshal(map[string]any{
		"model": c.Model, "max_tokens": maxTokens, "system": system,
		"messages": []any{map[string]any{"role": "user", "content": prompt}},
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("x-api-key", c.Key)
	req.Header.Set("anthropic-version", "2023-06-01")
	req.Header.Set("content-type", "application/json")
	resp, err := hc.Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("claude: %d %s", resp.StatusCode, strings.TrimSpace(string(data[:min(len(data), 300)])))
	}
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return "", err
	}
	var text strings.Builder
	for _, b := range r.Content {
		if b.Type == "text" {
			text.WriteString(b.Text)
		}
	}
	return text.String(), nil
}

// JSON sends one prompt and decodes Claude's reply (a JSON object) into out.
func (c *Client) JSON(ctx context.Context, system, prompt string, out any) error {
	s, err := c.Text(ctx, system, prompt, 1500, 60*time.Second)
	if err != nil {
		return err
	}
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return errors.New("claude did not return JSON")
	}
	return json.Unmarshal([]byte(s[i:j+1]), out)
}
