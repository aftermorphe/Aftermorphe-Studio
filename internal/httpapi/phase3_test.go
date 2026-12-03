package httpapi

import (
	"archive/zip"
	"bytes"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/ai"
	"github.com/aftermorphe/aftermorphe-studio/internal/canva"
)

// fakeClaude answers with a scripted list of responses and records requests.
type fakeClaude struct {
	mu      sync.Mutex
	replies []string
	reqs    []map[string]any
}

func (f *fakeClaude) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.reqs = append(f.reqs, b)
		if len(f.replies) == 0 {
			w.Write([]byte(`{"content":[{"type":"text","text":"no more"}],"stop_reason":"end_turn"}`))
			return
		}
		w.Write([]byte(f.replies[0]))
		f.replies = f.replies[1:]
	}))
	t.Cleanup(srv.Close)
	return srv
}

func withClaude(t *testing.T, f *fakeClaude) env {
	srv := f.server(t)
	e := setupWith(t, func(d *Deps) { d.AI = &ai.Client{Key: "k", Model: "m", Base: srv.URL} })
	e.login(t)
	return e
}

func TestChatToolLoop(t *testing.T) {
	f := &fakeClaude{replies: []string{
		`{"content":[{"type":"tool_use","id":"t1","name":"get_records","input":{"type":"clients"}},{"type":"tool_use","id":"t2","name":"add_task","input":{"title":"Send Sunrise the proposal","due":"2026-12-05"}}],"stop_reason":"tool_use"}`,
		`{"content":[{"type":"text","text":"Here's a draft."},{"type":"tool_use","id":"t3","name":"draft_email","input":{"to":"a@b.com","subject":"Proposal","body":"Hi"}}],"stop_reason":"tool_use"}`,
		`{"content":[{"type":"text","text":"I've opened an email draft and added a task."}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5}}`,
	}}
	e := withClaude(t, f)
	if resp, _ := e.do(t, "POST", "/api/c/clients", map[string]any{"name": "Sunrise Bakery", "cur": "INR"}, true); resp.StatusCode != 201 {
		t.Fatalf("create client %d", resp.StatusCode)
	}
	resp, out := e.do(t, "POST", "/api/ai/chat", map[string]any{
		"messages": []map[string]string{{"role": "user", "text": "Email Sunrise the proposal"}},
		"skill":    "b-voice",
		"files":    []map[string]string{{"name": "brief.txt", "type": "text/plain", "data": base64.StdEncoding.EncodeToString([]byte("Bakery in Kolkata"))}, {"name": "x.docx", "data": base64.StdEncoding.EncodeToString([]byte("PK"))}},
	}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("chat %d %v", resp.StatusCode, out)
	}
	if !strings.Contains(out["text"].(string), "email draft") {
		t.Errorf("text %v", out["text"])
	}
	acts := out["actions"].([]any)
	if len(acts) != 1 || acts[0].(map[string]any)["type"] != "email" || acts[0].(map[string]any)["to"] != "a@b.com" {
		t.Errorf("actions %v", acts)
	}
	if ch := out["changed"].([]any); len(ch) != 1 || ch[0] != "tasks" {
		t.Errorf("changed %v", ch)
	}
	if sk := out["skipped"].([]any); len(sk) != 1 || !strings.Contains(sk[0].(string), "x.docx") {
		t.Errorf("skipped %v", sk)
	}
	_, tasks := e.do(t, "GET", "/api/c", nil, true)
	if b, _ := json.Marshal(tasks); !strings.Contains(string(b), "Send Sunrise the proposal") {
		t.Errorf("task not saved: %s", b)
	}
	// The second request must echo the tool_use and carry tool results, including the client record.
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.reqs) != 3 {
		t.Fatalf("%d requests", len(f.reqs))
	}
	b, _ := json.Marshal(f.reqs[1]["messages"])
	if !strings.Contains(string(b), `"tool_result"`) || !strings.Contains(string(b), "Sunrise Bakery") || !strings.Contains(string(b), `"tool_use_id":"t2"`) {
		t.Errorf("second request missing tool results: %s", b)
	}
	first, _ := json.Marshal(f.reqs[0]["messages"])
	if !strings.Contains(string(first), "Bakery in Kolkata") {
		t.Error("attachment not sent")
	}
	if sys, _ := f.reqs[0]["system"].(string); !strings.Contains(sys, "Aftermorphe brand voice") {
		t.Error("skill not in system prompt")
	}
}

func TestChatNeedsKeyAndMessage(t *testing.T) {
	e := setup(t)
	e.login(t)
	if resp, _ := e.do(t, "POST", "/api/ai/chat", map[string]any{"messages": []map[string]string{{"role": "user", "text": "hi"}}}, true); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("no key: %d", resp.StatusCode)
	}
	e2 := withClaude(t, &fakeClaude{})
	if resp, _ := e2.do(t, "POST", "/api/ai/chat", map[string]any{"messages": []map[string]string{{"role": "assistant", "text": "hi"}}}, true); resp.StatusCode != 400 {
		t.Fatalf("no user message: %d", resp.StatusCode)
	}
}

func TestOutline(t *testing.T) {
	f := &fakeClaude{replies: []string{`{"content":[{"type":"text","text":"{\"title\":\"Growth plan\",\"sections\":[{\"title\":\"Today\",\"points\":[\"a\",\"\",\"b\"]},{\"title\":\"\",\"points\":[]}]}"}],"stop_reason":"end_turn"}`}}
	e := withClaude(t, f)
	resp, out := e.do(t, "POST", "/api/decks/outline", map[string]any{"type": "carousel", "brief": "Bakery", "count": 6}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("%d %v", resp.StatusCode, out)
	}
	secs := out["sections"].([]any)
	if out["title"] != "Growth plan" || len(secs) != 1 || len(secs[0].(map[string]any)["points"].([]any)) != 2 {
		t.Fatalf("%v", out)
	}
	f.mu.Lock()
	b, _ := json.Marshal(f.reqs[0])
	f.mu.Unlock()
	if !strings.Contains(string(b), "Carousel writer") || !strings.Contains(string(b), "exactly 6 carousel slides") {
		t.Errorf("prompt missing skill or count: %s", b)
	}
}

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
	if len(list) != 7 || list[6]["name"] != "SEO audit" || list[6]["src"] != "Imported" {
		t.Fatalf("skills %v", list)
	}
}

func TestCanvaNotConfigured(t *testing.T) {
	e := setupWith(t, func(d *Deps) { d.Canva = &canva.Client{} })
	e.login(t)
	_, st := e.do(t, "GET", "/api/canva/status", nil, true)
	if st["configured"] != false {
		t.Fatalf("%v", st)
	}
	if resp, _ := e.do(t, "POST", "/api/decks/canva", map[string]any{"title": "x", "sections": []map[string]any{{"title": "a"}}}, true); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("%d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/api/canva/open/../../x", nil, true); resp.StatusCode == http.StatusFound {
		t.Fatal("redirected for a bad id")
	}
}
