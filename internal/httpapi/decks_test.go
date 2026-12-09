package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestDeckPPTXAndSkills(t *testing.T) {
	e := setup(t)
	e.login(t)
	body, _ := json.Marshal(map[string]any{"title": "Plan", "type": "proposal", "client": "Sunrise", "sections": []map[string]any{{"title": "Today", "points": []string{"x"}}}})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/decks/pptx", bytes.NewReader(body))
	req.Header.Set("X-Studio", "1")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	data, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	if resp.StatusCode != 200 || resp.Header.Get("Content-Type") != pptxMime || !strings.Contains(resp.Header.Get("Content-Disposition"), "Plan.pptx") {
		t.Fatalf("%d %v", resp.StatusCode, resp.Header)
	}
	if _, err := zip.NewReader(bytes.NewReader(data), int64(len(data))); err != nil {
		t.Fatalf("not a zip: %v", err)
	}
	if resp, _ := e.do(t, "POST", "/api/decks/pptx", map[string]any{"title": "x", "sections": []any{}}, true); resp.StatusCode != 400 {
		t.Fatalf("empty deck: %d", resp.StatusCode)
	}
	resp, pv := e.do(t, "POST", "/api/decks/preview", map[string]any{"title": "Plan", "type": "proposal", "sections": []map[string]any{{"title": "Today", "points": []string{"2,400 — followers", "1.2% — engagement"}}}}, true)
	if resp.StatusCode != 200 || len(pv["slides"].([]any)) != 3 || pv["w"].(float64) < 959 {
		t.Fatalf("preview: %d %v", resp.StatusCode, pv["w"])
	}

	resp, out := e.do(t, "POST", "/api/skills/import", map[string]any{"files": []map[string]string{{"name": "seo-audit/SKILL.md", "text": "---\nname: SEO audit\ndescription: Audits\n---\nCheck speed."}, {"name": "empty.md", "text": "---\nname: x\n---\n"}}}, true)
	if resp.StatusCode != 200 || len(out["saved"].([]any)) != 1 || len(out["skipped"].([]any)) != 1 {
		t.Fatalf("import %d %v", resp.StatusCode, out)
	}
	req, _ = http.NewRequest("GET", e.srv.URL+"/api/skills", nil)
	req.Header.Set("X-Studio", "1")
	resp, _ = e.c.Do(req)
	var list []map[string]any
	json.NewDecoder(resp.Body).Decode(&list)
	resp.Body.Close()
	if len(list) != 9 || list[8]["name"] != "SEO audit" || list[8]["src"] != "Imported" {
		t.Fatalf("skills %v", list)
	}
}

func TestStudioAssetsRevalidate(t *testing.T) {
	e := setup(t)
	resp, err := e.c.Get(e.srv.URL + "/studio/app.js")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if cc := resp.Header.Get("Cache-Control"); cc != "private, no-cache" {
		t.Fatalf("studio assets must revalidate after a deploy, got %q", cc)
	}
}
