package llm

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestProviders(t *testing.T) {
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		seen = append(seen, r.URL.Path+" "+r.Header.Get("Authorization")+r.Header.Get("x-api-key")+" "+string(b))
		if strings.HasSuffix(r.URL.Path, "/messages") {
			_ = json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": "from claude"}}})
			return
		}
		if strings.Contains(string(b), "bad-model") {
			w.WriteHeader(404)
			_ = json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"message": "model not found"}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": " hello "}}}})
	}))
	defer srv.Close()
	keys := map[string]string{"openai.key": "sk-o", "anthropic.key": "sk-a", "openrouter.key": "sk-r", "aicustom.base": srv.URL + "/v1", "aicustom.key": "gk", "aicustom.name": "Groq", "aicustom.models": "llama-3.3-70b, mixtral"}
	c := &Client{Keys: func(p, f string) string { return keys[p+"."+f] }, OpenAIBase: srv.URL + "/oa", AnthropicBase: srv.URL + "/an", OpenRouterBase: srv.URL + "/or"}
	ctx := context.Background()
	for _, tc := range []struct{ p, model, want string }{{"openai", "", "hello"}, {"anthropic", "", "from claude"}, {"openrouter", "x/y", "hello"}, {"custom", "", "hello"}} {
		got, err := c.Complete(ctx, Ask{Provider: tc.p, Model: tc.model, System: "s", Prompt: "p", JSON: true})
		if err != nil || got != tc.want {
			t.Fatalf("%s: %q %v", tc.p, got, err)
		}
	}
	if !strings.Contains(seen[0], "/oa/chat/completions Bearer sk-o") || !strings.Contains(seen[0], `"model":"gpt-5-mini"`) || !strings.Contains(seen[0], "max_completion_tokens") || !strings.Contains(seen[0], "json_object") {
		t.Fatalf("openai request: %s", seen[0])
	}
	if !strings.Contains(seen[1], "/an/messages sk-a") || !strings.Contains(seen[1], "JSON object only") {
		t.Fatalf("anthropic request: %s", seen[1])
	}
	if !strings.Contains(seen[3], "/v1/chat/completions Bearer gk") || !strings.Contains(seen[3], `"model":"llama-3.3-70b"`) {
		t.Fatalf("custom request: %s", seen[3])
	}
	if _, err := c.Complete(ctx, Ask{Provider: "openai", Model: "bad-model", Prompt: "p"}); err == nil || !strings.Contains(err.Error(), "model not found") {
		t.Fatalf("error not passed on: %v", err)
	}
	if _, err := c.Complete(ctx, Ask{Provider: "gemini", Prompt: "p"}); err == nil || !strings.Contains(err.Error(), "isn't set up") {
		t.Fatalf("missing provider: %v", err)
	}
	ps := c.Providers()
	if ps[4].Name != "Groq (OpenAI-compatible)" || ps[4].Default != "llama-3.3-70b" || !ps[0].Ready || ps[1].Ready {
		t.Fatalf("providers: %+v", ps)
	}
	var o struct{ Score int }
	if err := JSONObject("```json\n{\"score\": 82}\n```", &o); err != nil || o.Score != 82 {
		t.Fatalf("json: %v %v", o, err)
	}
}
