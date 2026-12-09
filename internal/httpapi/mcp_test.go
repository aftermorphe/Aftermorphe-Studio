package httpapi

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"testing"
)

type mcpClient struct {
	e     env
	t     *testing.T
	token string
	ver   string // "" = legacy (no _meta); otherwise modern
	n     int
}

func newMCP(t *testing.T) *mcpClient {
	e := setup(t)
	e.login(t)
	_, info := e.do(t, "GET", "/api/connector", nil, true)
	tok, _ := info["token"].(string)
	if tok == "" || !strings.HasSuffix(info["urlWithToken"].(string), "/mcp/"+tok) {
		t.Fatalf("connector info %v", info)
	}
	return &mcpClient{e: e, t: t, token: tok}
}

func (c *mcpClient) raw(method string, params map[string]any, hdr map[string]string, path string) (int, map[string]any) {
	c.t.Helper()
	c.n++
	if params == nil {
		params = map[string]any{}
	}
	if c.ver != "" {
		params["_meta"] = map[string]any{"io.modelcontextprotocol/protocolVersion": c.ver, "io.modelcontextprotocol/clientInfo": map[string]string{"name": "test", "version": "1"}, "io.modelcontextprotocol/clientCapabilities": map[string]any{}}
	}
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": c.n, "method": method, "params": params})
	if path == "" {
		path = "/mcp"
	}
	req, _ := http.NewRequest("POST", c.e.srv.URL+path, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	if c.token != "" && path == "/mcp" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	if c.ver != "" {
		req.Header.Set("MCP-Protocol-Version", c.ver)
		req.Header.Set("Mcp-Method", method)
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		c.t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

// call runs a tool and returns its decoded JSON result (or the error text).
func (c *mcpClient) call(name string, args map[string]any) (map[string]any, bool) {
	c.t.Helper()
	code, out := c.raw("tools/call", map[string]any{"name": name, "arguments": args}, map[string]string{"Mcp-Name": name}, "")
	res, _ := out["result"].(map[string]any)
	if code != 200 || res == nil {
		c.t.Fatalf("%s: %d %v", name, code, out)
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] == true {
		return map[string]any{"error": text}, false
	}
	var v map[string]any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		c.t.Fatalf("%s: not JSON: %s", name, text)
	}
	return v, true
}

func TestMCPAuthAndTransport(t *testing.T) {
	c := newMCP(t)
	good := c.token
	c.token = "wrong"
	if code, _ := c.raw("tools/list", nil, nil, ""); code != 401 {
		t.Fatalf("wrong token: %d", code)
	}
	c.token = ""
	if code, out := c.raw("tools/list", nil, nil, "/mcp/"+good); code != 200 || len(out["result"].(map[string]any)["tools"].([]any)) != 26 {
		t.Fatalf("token in path: %d %v", code, out)
	}
	c.token = good
	if code, _ := c.raw("tools/list", nil, map[string]string{"Origin": "https://evil.example"}, ""); code != 403 {
		t.Fatalf("bad origin: %d", code)
	}
	if code, _ := c.raw("tools/list", nil, map[string]string{"Origin": "https://claude.ai"}, ""); code != 200 {
		t.Fatalf("claude.ai origin: %d", code)
	}
	req, _ := http.NewRequest("GET", c.e.srv.URL+"/mcp", nil)
	req.Header.Set("Authorization", "Bearer "+good)
	if resp, _ := http.DefaultClient.Do(req); resp.StatusCode != 405 {
		t.Fatalf("GET: %d", resp.StatusCode)
	}
	// notification → 202, no body
	req, _ = http.NewRequest("POST", c.e.srv.URL+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","method":"notifications/initialized"}`))
	req.Header.Set("Authorization", "Bearer "+good)
	resp, _ := http.DefaultClient.Do(req)
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 202 || len(b) != 0 {
		t.Fatalf("notification: %d %q", resp.StatusCode, b)
	}
}

func TestMCPLegacyAndModernHandshake(t *testing.T) {
	c := newMCP(t)
	_, out := c.raw("initialize", map[string]any{"protocolVersion": "2025-06-18", "capabilities": map[string]any{}, "clientInfo": map[string]string{"name": "x", "version": "1"}}, nil, "")
	res := out["result"].(map[string]any)
	if res["protocolVersion"] != "2025-06-18" || res["serverInfo"].(map[string]any)["name"] != "aftermorphe-studio" || res["instructions"] == "" {
		t.Fatalf("initialize %v", out)
	}
	_, out = c.raw("initialize", map[string]any{"protocolVersion": "2099-01-01"}, nil, "")
	if out["result"].(map[string]any)["protocolVersion"] != "2025-11-25" {
		t.Fatalf("unknown legacy version should fall back: %v", out)
	}
	c.ver = "2026-07-28"
	code, out := c.raw("server/discover", nil, nil, "")
	if code != 200 || len(out["result"].(map[string]any)["supportedVersions"].([]any)) != 4 {
		t.Fatalf("discover %d %v", code, out)
	}
	if code, out := c.raw("no/such", nil, nil, ""); code != 404 || out["error"].(map[string]any)["code"].(float64) != -32601 {
		t.Fatalf("unknown modern method %d %v", code, out)
	}
	c.ver = "1900-01-01"
	if code, out := c.raw("tools/list", nil, nil, ""); code != 400 || out["error"].(map[string]any)["code"].(float64) != -32022 {
		t.Fatalf("unsupported version %d %v", code, out)
	}
	c.ver = "2026-07-28"
	if code, out := c.raw("tools/list", nil, map[string]string{"Mcp-Method": "tools/call"}, ""); code != 400 || out["error"].(map[string]any)["code"].(float64) != -32020 {
		t.Fatalf("header mismatch %d %v", code, out)
	}
}

func TestMCPTools(t *testing.T) {
	c := newMCP(t)
	c.ver = "2026-07-28"
	r, ok := c.call("create_lead", map[string]any{"name": "Priya Sen", "company": "Sunrise Bakery", "email": "priya@sunrise.in", "source": "Instagram", "follow_up": "2020-01-01", "budget": 50000, "currency": "INR"})
	if !ok {
		t.Fatalf("create_lead %v", r)
	}
	id := r["created"].(map[string]any)["id"].(string)
	if r, ok := c.call("create_lead", map[string]any{"name": "Dup", "email": "priya@sunrise.in"}); ok || !strings.Contains(r["error"].(string), "already exists") {
		t.Fatalf("duplicate %v", r)
	}
	if r, ok := c.call("update_lead", map[string]any{"id": id, "stage": "Contacted", "add_note": "Called, wants a proposal"}); !ok || r["updated"].(map[string]any)["stage"] != "Contacted" {
		t.Fatalf("update_lead %v", r)
	}
	if r, ok := c.call("log_activity", map[string]any{"lead_id": id, "type": "Call", "text": "20 min call"}); !ok {
		t.Fatalf("log %v", r)
	}
	r, _ = c.call("get_lead", map[string]any{"id": id})
	if b, _ := json.Marshal(r); !strings.Contains(string(b), "20 min call") || !strings.Contains(string(b), "wants a proposal") {
		t.Fatalf("get_lead %s", b)
	}
	if r, ok := c.call("create_record", map[string]any{"type": "tasks", "fields": map[string]any{"title": "Send proposal", "due": "2020-01-02", "priority": "High"}}); !ok {
		t.Fatalf("create task %v", r)
	}
	if r, ok := c.call("create_record", map[string]any{"type": "tasks", "fields": map[string]any{"title": "x", "colour": "red"}}); ok || !strings.Contains(r["error"].(string), "unknown fields") {
		t.Fatalf("unknown field %v", r)
	}
	r, _ = c.call("create_record", map[string]any{"type": "invoices", "fields": map[string]any{"number": "AM-001", "client": "Sunrise Bakery", "amount": 75000, "cur": "INR", "status": "Sent", "due": "2020-01-01"}})
	invID := r["created"].(map[string]any)["id"].(string)
	ov, _ := c.call("studio_overview", nil)
	if len(ov["follow_ups_due"].([]any)) != 1 || len(ov["tasks_due"].([]any)) != 1 || len(ov["overdue_invoices"].([]any)) != 1 {
		t.Fatalf("overview %v", ov)
	}
	if r, ok := c.call("update_record", map[string]any{"type": "invoices", "id": invID, "fields": map[string]any{"status": "Paid"}}); !ok || r["updated"].(map[string]any)["status"] != "Paid" || r["updated"].(map[string]any)["number"] != "AM-001" {
		t.Fatalf("update_record must keep other fields %v", r)
	}
	if r, _ := c.call("list_records", map[string]any{"type": "leads", "query": "sunrise"}); r["total"].(float64) != 1 {
		t.Fatalf("list leads %v", r)
	}
	if r, ok := c.call("get_skill", map[string]any{"id": "b-carousel"}); !ok || !strings.Contains(r["instructions"].(string), "hook") {
		t.Fatalf("skill %v", r)
	}
	if r, _ := c.call("list_skills", nil); len(r["skills"].([]any)) != 8 {
		t.Fatalf("skills %v", r)
	}
	if r, ok := c.call("build_deck", map[string]any{"title": "Plan", "slides": []any{map[string]any{"title": "a"}}}); ok || !strings.Contains(r["error"].(string), "Google") {
		t.Fatalf("deck without Google %v", r)
	}
	if r, ok := c.call("send_email", map[string]any{"to": []string{"a@b.c"}, "subject": "x", "body": "y"}); ok {
		t.Fatalf("email without Google %v", r)
	}
	code, out := c.raw("tools/call", map[string]any{"name": "nope"}, map[string]string{"Mcp-Name": "nope"}, "")
	if code != 200 || out["error"] == nil {
		t.Fatalf("unknown tool %d %v", code, out)
	}
}

// Claude drafts posts; only the Studio panel schedules and publishes them.
func TestMCPPostsStopAtReady(t *testing.T) {
	c := newMCP(t)
	if r, ok := c.call("create_record", map[string]any{"type": "posts", "fields": map[string]any{"title": "Hooks", "platform": "Instagram", "status": "Scheduled", "date": "2030-01-01"}}); ok || !strings.Contains(r["error"].(string), "set in Studio") {
		t.Fatalf("Claude scheduled a post: %v", r)
	}
	if r, ok := c.call("create_record", map[string]any{"type": "posts", "fields": map[string]any{"title": "Hooks", "link": "https://instagram.com/p/x"}}); ok {
		t.Fatalf("Claude set the Instagram link: %v", r)
	}
	r, ok := c.call("create_record", map[string]any{"type": "posts", "fields": map[string]any{"title": "Hooks", "platform": "Instagram", "status": "Ready", "notes": "v1"}})
	if !ok {
		t.Fatalf("draft: %v", r)
	}
	id := r["created"].(map[string]any)["id"].(string)

	// Sagnik schedules it in Studio.
	_, all := c.e.do(t, "GET", "/api/c", nil, true)
	var rec map[string]any
	for _, x := range all["posts"].([]any) {
		if x.(map[string]any)["_id"] == id {
			rec = x.(map[string]any)
		}
	}
	body := map[string]any{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			body[k] = v
		}
	}
	body["status"], body["date"] = "Scheduled", "2030-01-01"
	if resp, out := c.e.do(t, "PUT", "/api/c/posts/"+id, body, true); resp.StatusCode != 200 || out["status"] != "Scheduled" {
		t.Fatalf("schedule in Studio: %d %v", resp.StatusCode, out)
	}

	// Claude edits the caption: the post goes back to Ready for approval.
	r, ok = c.call("update_record", map[string]any{"type": "posts", "id": id, "fields": map[string]any{"notes": "v2"}})
	if !ok || !strings.Contains(str(r["note"]), "schedule it again") || r["updated"].(map[string]any)["status"] != "Ready" {
		t.Fatalf("edit of a scheduled post: %v", r)
	}
	if _, ok := mcpHandlers["publish_post"]; ok {
		t.Fatal("publish_post is still a connector tool")
	}
}
