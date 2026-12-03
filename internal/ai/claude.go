// Package ai calls the Anthropic Messages API for Studio's Claude features:
// qualifying a lead, reading a pasted DM into lead fields, the Ask Claude
// chat (with tools) and drafting deck outlines.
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
var ErrDisabled = errors.New("Claude features are off: add an ANTHROPIC_API_KEY on the server")

// APIError is an error answer from the API, worded for the admin.
type APIError struct {
	Status int
	Type   string
	Msg    string
}

func (e *APIError) Error() string {
	switch {
	case e.Status == http.StatusUnauthorized:
		return "The Claude API key was rejected. Check ANTHROPIC_API_KEY."
	case e.Status == http.StatusTooManyRequests || e.Status == 529:
		return "Claude is busy right now. Try again in a minute."
	case strings.Contains(strings.ToLower(e.Msg), "credit balance"):
		return "Your Anthropic account is out of credit. Add credit in the Anthropic Console."
	case e.Status == http.StatusRequestEntityTooLarge || strings.Contains(e.Msg, "too long") || strings.Contains(e.Msg, "too large"):
		return "That's too much for Claude in one go. Attach fewer or smaller files."
	}
	return fmt.Sprintf("Claude couldn't answer (%d %s).", e.Status, e.Type)
}

// Enabled reports whether a key is configured.
func (c *Client) Enabled() bool { return c != nil && c.Key != "" }

// Block is one content block (text, image, document, tool_use, tool_result).
type Block = map[string]any

// Text returns a text content block.
func Text(s string) Block { return Block{"type": "text", "text": s} }

// Message is one turn. Content is a string or a list of blocks.
type Message struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

// Tool is a function Claude may call.
type Tool struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"input_schema"`
}

// Request is one Messages API call.
type Request struct {
	System    string
	Messages  []Message
	Tools     []Tool
	MaxTokens int
}

// Response is Claude's answer.
type Response struct {
	Raw        []json.RawMessage // content blocks exactly as sent, to echo back in the next turn
	Blocks     []RespBlock
	StopReason string
	Usage      Usage
}

// RespBlock is a decoded content block.
type RespBlock struct {
	Type  string          `json:"type"`
	Text  string          `json:"text"`
	ID    string          `json:"id"`
	Name  string          `json:"name"`
	Input json.RawMessage `json:"input"`
}

// Usage counts tokens.
type Usage struct {
	In  int `json:"input_tokens"`
	Out int `json:"output_tokens"`
}

// Text joins the response's text blocks.
func (r Response) Text() string {
	var b strings.Builder
	for _, x := range r.Blocks {
		if x.Type == "text" {
			b.WriteString(x.Text)
		}
	}
	return strings.TrimSpace(b.String())
}

// Messages sends one request.
func (c *Client) Messages(ctx context.Context, in Request) (Response, error) {
	if !c.Enabled() {
		return Response{}, ErrDisabled
	}
	base := c.Base
	if base == "" {
		base = "https://api.anthropic.com"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 120 * time.Second}
	}
	if in.MaxTokens <= 0 {
		in.MaxTokens = 1500
	}
	req := map[string]any{"model": c.Model, "max_tokens": in.MaxTokens, "messages": in.Messages}
	if in.System != "" {
		req["system"] = in.System
	}
	if len(in.Tools) > 0 {
		req["tools"] = in.Tools
	}
	body, err := json.Marshal(req)
	if err != nil {
		return Response{}, err
	}
	hr, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return Response{}, err
	}
	hr.Header.Set("x-api-key", c.Key)
	hr.Header.Set("anthropic-version", "2023-06-01")
	hr.Header.Set("content-type", "application/json")
	resp, err := hc.Do(hr)
	if err != nil {
		return Response{}, err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error struct{ Type, Message string } `json:"error"`
		}
		_ = json.Unmarshal(data, &e)
		return Response{}, &APIError{Status: resp.StatusCode, Type: e.Error.Type, Msg: e.Error.Message}
	}
	var r struct {
		Content    []json.RawMessage `json:"content"`
		StopReason string            `json:"stop_reason"`
		Usage      Usage             `json:"usage"`
	}
	if err := json.Unmarshal(data, &r); err != nil {
		return Response{}, err
	}
	out := Response{Raw: r.Content, StopReason: r.StopReason, Usage: r.Usage}
	for _, raw := range r.Content {
		var b RespBlock
		if json.Unmarshal(raw, &b) == nil {
			out.Blocks = append(out.Blocks, b)
		}
	}
	return out, nil
}

// JSON sends one prompt and decodes Claude's reply (a JSON object) into out.
func (c *Client) JSON(ctx context.Context, system, prompt string, out any) error {
	return c.JSONBlocks(ctx, system, []Block{Text(prompt)}, 1500, out)
}

// JSONBlocks is JSON with any content blocks (files, images) in the prompt.
func (c *Client) JSONBlocks(ctx context.Context, system string, blocks []Block, maxTokens int, out any) error {
	r, err := c.Messages(ctx, Request{System: system, MaxTokens: maxTokens, Messages: []Message{{Role: "user", Content: blocks}}})
	if err != nil {
		return err
	}
	s := r.Text()
	i, j := strings.Index(s, "{"), strings.LastIndex(s, "}")
	if i < 0 || j <= i {
		return errors.New("claude did not return JSON")
	}
	return json.Unmarshal([]byte(s[i:j+1]), out)
}
