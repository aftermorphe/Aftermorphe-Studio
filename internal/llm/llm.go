// Package llm gives workflows one way to ask any configured language model
// for text: OpenAI, Google Gemini, Anthropic Claude, OpenRouter, or any
// OpenAI-compatible service (Groq, DeepSeek, Mistral, a local model). Keys
// and addresses come from Studio's Connections; nothing is fixed in code.
package llm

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

	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
)

// Provider describes one AI service as the editor shows it.
type Provider struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Ready    bool     `json:"ready"`
	Models   []string `json:"models"` // suggestions; any model name can be typed
	Default  string   `json:"default"`
	Settings string   `json:"settings"` // Connections entry to set it up
}

// Keys reads a Connections value (provider, field).
type Keys func(provider, field string) string

// Client asks the configured providers.
type Client struct {
	Keys   Keys
	Gemini *gemini.Client
	HTTP   *http.Client
	// Base addresses, for tests.
	OpenAIBase, AnthropicBase, OpenRouterBase string
}

// Ask is one request.
type Ask struct {
	Provider string // openai, gemini, anthropic, openrouter, custom
	Model    string // empty: the provider's default
	System   string
	Prompt   string
	JSON     bool // ask for a JSON object
	MaxOut   int
}

var catalogue = []Provider{
	{ID: "openai", Name: "OpenAI", Models: []string{"gpt-5-mini", "gpt-5", "gpt-5-nano", "gpt-4.1-mini", "gpt-4o-mini"}, Default: "gpt-5-mini", Settings: "openai"},
	{ID: "gemini", Name: "Google Gemini", Models: []string{"gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-3.5-flash", "gemini-2.5-pro"}, Default: "gemini-2.5-flash", Settings: "google"},
	{ID: "anthropic", Name: "Anthropic Claude", Models: []string{"claude-haiku-5-5", "claude-sonnet-5-5", "claude-opus-5-5"}, Default: "claude-haiku-5-5", Settings: "anthropic"},
	{ID: "openrouter", Name: "OpenRouter (any model)", Models: []string{"openai/gpt-5-mini", "anthropic/claude-haiku-5-5", "google/gemini-2.5-flash", "meta-llama/llama-4-maverick", "deepseek/deepseek-chat", "mistralai/mistral-medium-3"}, Default: "openai/gpt-5-mini", Settings: "openrouter"},
	{ID: "custom", Name: "Custom (OpenAI-compatible)", Settings: "aicustom"},
}

// Providers lists every provider and whether it's set up.
func (c *Client) Providers() []Provider {
	out := make([]Provider, 0, len(catalogue))
	for _, p := range catalogue {
		p.Ready = c.ready(p.ID)
		if p.ID == "custom" {
			if n := strings.TrimSpace(c.Keys("aicustom", "name")); n != "" {
				p.Name = n + " (OpenAI-compatible)"
			}
			for _, m := range strings.Split(c.Keys("aicustom", "models"), ",") {
				if m = strings.TrimSpace(m); m != "" {
					p.Models = append(p.Models, m)
				}
			}
			if len(p.Models) > 0 {
				p.Default = p.Models[0]
			}
		}
		out = append(out, p)
	}
	return out
}

func (c *Client) ready(id string) bool {
	switch id {
	case "openai":
		return c.Keys("openai", "key") != ""
	case "gemini":
		return c.Gemini != nil && c.Gemini.Enabled()
	case "anthropic":
		return c.Keys("anthropic", "key") != ""
	case "openrouter":
		return c.Keys("openrouter", "key") != ""
	case "custom":
		return c.Keys("aicustom", "base") != ""
	}
	return false
}

// ErrNotSetUp means the chosen provider has no key.
type ErrNotSetUp struct{ Provider string }

func (e ErrNotSetUp) Error() string {
	for _, p := range catalogue {
		if p.ID == e.Provider {
			return p.Name + " isn't set up: add its key in Connections → API keys"
		}
	}
	return "choose an AI provider"
}

func defaultModel(id string) string {
	for _, p := range catalogue {
		if p.ID == id {
			return p.Default
		}
	}
	return ""
}

// Complete asks the provider and returns its text.
func (c *Client) Complete(ctx context.Context, a Ask) (string, error) {
	if a.Provider == "" {
		a.Provider = "gemini"
	}
	if !c.ready(a.Provider) {
		return "", ErrNotSetUp{a.Provider}
	}
	if a.MaxOut <= 0 {
		a.MaxOut = 1200
	}
	if a.Model == "" {
		a.Model = defaultModel(a.Provider)
		if a.Provider == "custom" {
			ps := c.Providers()
			a.Model = ps[len(ps)-1].Default
		}
	}
	switch a.Provider {
	case "gemini":
		ans, err := c.Gemini.Generate(ctx, gemini.Ask{System: a.System, Parts: []gemini.Part{gemini.Text(a.Prompt)}, JSON: a.JSON, MaxOut: a.MaxOut, Model: a.Model})
		return strings.TrimSpace(ans.Text), err
	case "anthropic":
		return c.anthropic(ctx, a)
	case "openai":
		return c.chat(ctx, orDefault(c.OpenAIBase, "https://api.openai.com/v1"), c.Keys("openai", "key"), a, true)
	case "openrouter":
		return c.chat(ctx, orDefault(c.OpenRouterBase, "https://openrouter.ai/api/v1"), c.Keys("openrouter", "key"), a, false)
	case "custom":
		return c.chat(ctx, strings.TrimRight(c.Keys("aicustom", "base"), "/"), c.Keys("aicustom", "key"), a, false)
	}
	return "", fmt.Errorf("unknown AI provider %q", a.Provider)
}

func orDefault(v, d string) string {
	if v != "" {
		return strings.TrimRight(v, "/")
	}
	return d
}

func (c *Client) httpc() *http.Client {
	if c.HTTP != nil {
		return c.HTTP
	}
	return &http.Client{Timeout: 120 * time.Second}
}

func (c *Client) post(ctx context.Context, url string, headers map[string]string, body any, out any) error {
	b, _ := json.Marshal(body)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	res, err := c.httpc().Do(req)
	if err != nil {
		return err
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode >= 300 {
		var e struct {
			Error any `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		msg := res.Status
		switch v := e.Error.(type) {
		case map[string]any:
			if m, ok := v["message"].(string); ok && m != "" {
				msg = m
			}
		case string:
			msg = v
		}
		return fmt.Errorf("%s (HTTP %d)", msg, res.StatusCode)
	}
	return json.Unmarshal(raw, out)
}

// chat calls an OpenAI-style chat completions endpoint.
func (c *Client) chat(ctx context.Context, base, key string, a Ask, openai bool) (string, error) {
	msgs := []map[string]string{}
	if a.System != "" {
		msgs = append(msgs, map[string]string{"role": "system", "content": a.System})
	}
	msgs = append(msgs, map[string]string{"role": "user", "content": a.Prompt})
	body := map[string]any{"model": a.Model, "messages": msgs}
	if openai {
		body["max_completion_tokens"] = a.MaxOut
	} else {
		body["max_tokens"] = a.MaxOut
	}
	if a.JSON {
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	h := map[string]string{}
	if key != "" {
		h["Authorization"] = "Bearer " + key
	}
	var r struct {
		Choices []struct {
			Message struct {
				Content string `json:"content"`
			} `json:"message"`
		} `json:"choices"`
	}
	if err := c.post(ctx, base+"/chat/completions", h, body, &r); err != nil {
		return "", err
	}
	if len(r.Choices) == 0 {
		return "", errors.New("the model sent no answer")
	}
	return strings.TrimSpace(r.Choices[0].Message.Content), nil
}

func (c *Client) anthropic(ctx context.Context, a Ask) (string, error) {
	sys := a.System
	if a.JSON {
		sys = strings.TrimSpace(sys + "\nAnswer with one JSON object only, no other text.")
	}
	body := map[string]any{"model": a.Model, "max_tokens": a.MaxOut, "messages": []map[string]string{{"role": "user", "content": a.Prompt}}}
	if sys != "" {
		body["system"] = sys
	}
	var r struct {
		Content []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		} `json:"content"`
	}
	err := c.post(ctx, orDefault(c.AnthropicBase, "https://api.anthropic.com/v1")+"/messages",
		map[string]string{"x-api-key": c.Keys("anthropic", "key"), "anthropic-version": "2023-06-01"}, body, &r)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, p := range r.Content {
		if p.Type == "text" {
			b.WriteString(p.Text)
		}
	}
	return strings.TrimSpace(b.String()), nil
}

// JSONObject pulls the first JSON object out of a model's answer (models
// sometimes wrap it in ``` fences or add a sentence).
func JSONObject(s string, out any) error {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(strings.TrimPrefix(s, "```json"), "```")
	s = strings.TrimSuffix(strings.TrimSpace(s), "```")
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j < i {
		return errors.New("the model didn't answer with JSON")
	}
	return json.Unmarshal([]byte(s[i:j+1]), out)
}
