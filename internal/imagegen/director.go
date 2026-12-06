package imagegen

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultDirectorModel is the chat model that runs a skill as creative
// director. "chat-latest" points at the latest model used in ChatGPT, which
// is how ChatGPT itself turns a request into an image prompt. Override with
// OPENAI_DIRECTOR_MODEL.
const DefaultDirectorModel = "chat-latest"

// DirectorUsage is the chat model's token use for one art direction.
type DirectorUsage struct {
	Model  string `json:"model"`
	Input  int    `json:"input_tokens"`
	Output int    `json:"output_tokens"`
}

// directorFrame wraps the skill: inside Studio the director writes the art
// direction and the final prompt, and Studio does the generating.
const directorFrame = `You are the creative director inside Aftermorphe Studio, an advertising agency's production tool.
Follow the skill below to interpret the brief and the attached images, and write the art direction.
Studio, not you, sends the result to the image model (GPT Image), so:
- Do steps 1 and 2 of the skill (read the brief, build the art direction). Do not ask questions: use sensible defaults.
- Then output ONLY the final image-generation prompt, ready to send as is. No preamble, no headings like "Prompt:", no explanation, no markdown.
- The image model receives the attached images in the same order as here. Refer to them as "Image 1", "Image 2" and so on, and say what each is for, exactly as the brief assigns.
- Write the prompt in plain photographic language. Keep it under 900 words.

=== SKILL ===
`

// Direct runs a skill as creative director: the chat model reads the brief
// and the images (in order) and returns the image prompt.
func (c *Client) Direct(ctx context.Context, skill, brief string, images []Input) (string, DirectorUsage, error) {
	text, u, err := c.respond(ctx, directorFrame+strings.TrimSpace(skill), brief, images, 3*time.Minute)
	if err != nil {
		return "", u, err
	}
	prompt := cleanPrompt(text)
	if prompt == "" {
		return "", DirectorUsage{}, errors.New("the creative director returned no prompt")
	}
	return prompt, u, nil
}

// Respond sends instructions and a text input to the Responses API with the
// director model and returns the reply text (used for audit write-ups).
func (c *Client) Respond(ctx context.Context, instructions, input string) (string, error) {
	t, _, err := c.respond(ctx, instructions, input, nil, 4*time.Minute)
	return t, err
}

func (c *Client) respond(ctx context.Context, instructions, input string, images []Input, timeout time.Duration) (string, DirectorUsage, error) {
	if !c.Enabled() {
		return "", DirectorUsage{}, ErrDisabled
	}
	model := c.DirectorModel
	if model == "" {
		model = DefaultDirectorModel
	}
	base := c.Base
	if base == "" {
		base = "https://api.openai.com/v1"
	}
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: timeout}
	}
	content := []map[string]any{{"type": "input_text", "text": input}}
	for _, in := range images {
		content = append(content, map[string]any{"type": "input_image", "detail": "high",
			"image_url": "data:" + in.Type + ";base64," + base64.StdEncoding.EncodeToString(in.Data)})
	}
	body, _ := json.Marshal(map[string]any{
		"model":        model,
		"instructions": instructions,
		"input":        []any{map[string]any{"role": "user", "content": content}},
		"store":        false,
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/responses", bytes.NewReader(body))
	if err != nil {
		return "", DirectorUsage{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.key())
	req.Header.Set("Content-Type", "application/json")
	res, err := hc.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", DirectorUsage{}, errors.New("the AI took too long to answer")
		}
		return "", DirectorUsage{}, fmt.Errorf("openai: %w", err)
	}
	defer res.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(res.Body, 4<<20))
	var out struct {
		Output []struct {
			Type    string `json:"type"`
			Content []struct {
				Type string `json:"type"`
				Text string `json:"text"`
			} `json:"content"`
		} `json:"output"`
		Usage struct {
			Input  int `json:"input_tokens"`
			Output int `json:"output_tokens"`
		} `json:"usage"`
		Error *struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	_ = json.Unmarshal(data, &out)
	if res.StatusCode != http.StatusOK {
		msg := res.Status
		if out.Error != nil && out.Error.Message != "" {
			msg = out.Error.Message
		}
		return "", DirectorUsage{}, &APIError{Status: res.StatusCode, Message: "creative director: " + msg}
	}
	var text strings.Builder
	for _, o := range out.Output {
		if o.Type != "message" {
			continue
		}
		for _, c := range o.Content {
			if c.Type == "output_text" {
				text.WriteString(c.Text)
			}
		}
	}
	return text.String(), DirectorUsage{Model: model, Input: out.Usage.Input, Output: out.Usage.Output}, nil
}

// cleanPrompt strips wrappers a chat model sometimes adds anyway.
func cleanPrompt(s string) string {
	s = strings.TrimSpace(s)
	s = strings.TrimPrefix(s, "```text")
	s = strings.TrimPrefix(s, "```")
	s = strings.TrimSuffix(s, "```")
	s = strings.TrimSpace(s)
	for _, p := range []string{"Prompt:", "Final prompt:", "Image prompt:", "**Prompt:**", "**Final prompt:**"} {
		if strings.HasPrefix(strings.ToLower(s), strings.ToLower(p)) {
			s = strings.TrimSpace(s[len(p):])
		}
	}
	if r := []rune(s); len(r) > 30000 {
		s = string(r[:30000])
	}
	return s
}

// DirectorBrief is what the creative director reads: the brief, the role of
// each attached image, and the format.
func DirectorBrief(b Brief) string {
	var p strings.Builder
	if t := strings.TrimSpace(b.Text); t != "" {
		p.WriteString("BRIEF:\n" + t + "\n\n")
	}
	p.WriteString("ATTACHED IMAGES (in this order):\n")
	n := 1
	if b.HasProduct {
		protect := strings.TrimSpace(b.Protect)
		if protect == "" {
			protect = "the whole product: shape, proportions, cap, label, logo, colours"
		}
		fmt.Fprintf(&p, "Image %d: exact product reference (hero product). Must not change: %s.\n", n, protect)
		n++
	}
	for i, role := range b.Refs {
		fmt.Fprintf(&p, "Image %d%s: %s reference.\n", n, b.tagNote(i), strings.ToLower(roleName(role)))
		n++
	}
	if n == 1 {
		p.WriteString("None.\n")
	}
	if b.Client != "" {
		p.WriteString("\nCLIENT: " + b.Client + "\n")
	}
	if d := strings.TrimSpace(b.Direction); d != "" {
		p.WriteString("DIRECTION PRESET: " + d + "\n")
	}
	if a := strings.TrimSpace(b.Aspect); a != "" {
		p.WriteString("FORMAT: " + a + " frame.\n")
	}
	return p.String()
}
