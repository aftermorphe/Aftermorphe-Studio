package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
)

func TestAssistOffWithoutKey(t *testing.T) {
	e := setupWith(t, func(d *Deps) { d.Gemini = &gemini.Client{KeyFunc: func() string { return "" }} })
	e.login(t)
	resp, out := e.do(t, "POST", "/api/assist/caption", map[string]any{"media": []string{"1AbCdEfGhIjK"}}, true)
	if resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "Gemini API key") {
		t.Fatalf("%d %v", resp.StatusCode, out)
	}
	_, v := e.do(t, "GET", "/api/assist/voices", nil, true)
	if v["enabled"] != false || len(v["voices"].([]any)) != 30 {
		t.Fatalf("voices %v", v)
	}
}

func TestAssistSearchSkillsByMeaning(t *testing.T) {
	// Fake embeddings: the query and the Ad image prompts skill point the same way.
	g := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Requests []struct {
				Content struct {
					Parts []struct{ Text string } `json:"parts"`
				} `json:"content"`
			} `json:"requests"`
		}
		b, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(b, &body)
		var out []map[string]any
		for _, q := range body.Requests {
			t := q.Content.Parts[0].Text
			v := []float32{0, 1}
			if strings.HasPrefix(t, "Ad image prompts") || strings.Contains(t, "photo") {
				v = []float32{1, 0}
			}
			out = append(out, map[string]any{"values": v})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"embeddings": out})
	}))
	defer g.Close()
	e := setupWith(t, func(d *Deps) { d.Gemini = &gemini.Client{KeyFunc: func() string { return "k" }, Base: g.URL} })
	e.login(t)
	resp, out := e.do(t, "POST", "/api/assist/search", map[string]any{"kind": "skills", "q": "brief for a product photo"}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %v", resp.StatusCode, out)
	}
	hits := out["hits"].([]any)
	if len(hits) != 1 || hits[0].(map[string]any)["id"] != "b-image" {
		t.Fatalf("hits %v", hits)
	}
}
