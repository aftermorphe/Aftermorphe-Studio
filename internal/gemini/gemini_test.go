package gemini

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"math"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fake(t *testing.T, h func(path string, body map[string]any) (int, any)) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("x-goog-api-key") != "k" {
			t.Errorf("missing key header")
		}
		var body map[string]any
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		code, out := h(r.URL.Path, body)
		w.WriteHeader(code)
		_ = json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(srv.Close)
	return &Client{KeyFunc: func() string { return "k" }, Base: srv.URL}
}

func TestGenerateFallsBackAndReadsSources(t *testing.T) {
	var tried []string
	c := fake(t, func(path string, body map[string]any) (int, any) {
		tried = append(tried, path)
		if strings.Contains(path, "gemini-3.5-flash") {
			return 404, map[string]any{"error": map[string]any{"code": 404, "message": "models/gemini-3.5-flash is not found", "status": "NOT_FOUND"}}
		}
		if body["systemInstruction"] == nil || body["generationConfig"].(map[string]any)["responseMimeType"] != "application/json" {
			t.Errorf("body: %v", body)
		}
		parts := body["contents"].([]any)[0].(map[string]any)["parts"].([]any)
		if len(parts) != 2 || parts[1].(map[string]any)["inlineData"] == nil {
			t.Errorf("parts: %v", parts)
		}
		return 200, map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "```json\n{\"verdict\":\"ready\"}\n```"}}},
			"groundingMetadata": map[string]any{"groundingChunks": []any{map[string]any{"web": map[string]any{"uri": "https://example.com", "title": "Ex"}}}}}}}
	})
	a, err := c.Generate(context.Background(), Ask{System: "s", Parts: []Part{Text("hi"), Media("image/jpeg", []byte{1, 2})}, JSON: true})
	if err != nil {
		t.Fatal(err)
	}
	if a.Model != "gemini-2.5-flash" || len(tried) != 2 || len(a.Sources) != 1 {
		t.Fatalf("%+v %v", a, tried)
	}
	var v struct{ Verdict string }
	if err := JSONOut(a.Text, &v); err != nil || v.Verdict != "ready" {
		t.Fatalf("json: %v %+v", err, v)
	}
}

func TestQuotaMessage(t *testing.T) {
	c := fake(t, func(string, map[string]any) (int, any) {
		return 429, map[string]any{"error": map[string]any{"code": 429, "message": "Quota exceeded for requests per day", "status": "RESOURCE_EXHAUSTED"}}
	})
	_, err := c.Generate(context.Background(), Ask{Parts: []Part{Text("hi")}})
	var ae *APIError
	if !errors.As(err, &ae) || !strings.Contains(err.Error(), "free-tier limit") {
		t.Fatalf("%v", err)
	}
}

func TestSpeakWrapsPCM(t *testing.T) {
	pcm := make([]byte, 48000) // one second at 24 kHz, 16-bit
	c := fake(t, func(path string, body map[string]any) (int, any) {
		gc := body["generationConfig"].(map[string]any)
		if gc["responseModalities"].([]any)[0] != "AUDIO" {
			t.Errorf("modalities: %v", gc)
		}
		name := gc["speechConfig"].(map[string]any)["voiceConfig"].(map[string]any)["prebuiltVoiceConfig"].(map[string]any)["voiceName"]
		if name != "Puck" {
			t.Errorf("voice: %v", name)
		}
		return 200, map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"inlineData": map[string]any{"mimeType": "audio/L16;codec=pcm;rate=24000", "data": base64.StdEncoding.EncodeToString(pcm)}}}}}}}
	})
	sp, err := c.Speak(context.Background(), "Hello there", "puck", "warm")
	if err != nil {
		t.Fatal(err)
	}
	if string(sp.WAV[:4]) != "RIFF" || len(sp.WAV) != 44+len(pcm) || sp.Seconds != 1 {
		t.Fatalf("wav: %d bytes, %vs", len(sp.WAV), sp.Seconds)
	}
	if _, err := c.Speak(context.Background(), "  ", "Kore", ""); err == nil {
		t.Fatal("empty script should fail")
	}
}

func TestEmbedNormalizes(t *testing.T) {
	c := fake(t, func(path string, body map[string]any) (int, any) {
		reqs := body["requests"].([]any)
		if reqs[0].(map[string]any)["taskType"] != "RETRIEVAL_QUERY" {
			t.Errorf("task: %v", reqs[0])
		}
		var e []any
		for range reqs {
			e = append(e, map[string]any{"values": []float64{3, 4}})
		}
		return 200, map[string]any{"embeddings": e}
	})
	v, err := c.Embed(context.Background(), []string{"a", "b"}, true)
	if err != nil || len(v) != 2 {
		t.Fatal(err)
	}
	if math.Abs(Cosine(v[0], v[1])-1) > 1e-6 || math.Abs(float64(v[0][0])-0.6) > 1e-6 {
		t.Fatalf("%v", v)
	}
}

func TestNoKey(t *testing.T) {
	c := &Client{KeyFunc: func() string { return "" }}
	if _, err := c.Generate(context.Background(), Ask{}); !errors.Is(err, ErrNoKey) {
		t.Fatal(err)
	}
}
