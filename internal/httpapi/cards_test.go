package httpapi

import (
	"bytes"
	"encoding/base64"
	"image"
	"image/color"
	"image/jpeg"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

// cardCall runs a tool and returns its structured content (the card data).
func (c *mcpClient) cardCall(name string, args map[string]any) (map[string]any, string) {
	c.t.Helper()
	code, out := c.raw("tools/call", map[string]any{"name": name, "arguments": args}, map[string]string{"Mcp-Name": name}, "")
	res, _ := out["result"].(map[string]any)
	if code != 200 || res == nil {
		c.t.Fatalf("%s: %d %v", name, code, out)
	}
	text := res["content"].([]any)[0].(map[string]any)["text"].(string)
	if res["isError"] == true {
		return nil, text
	}
	sc, _ := res["structuredContent"].(map[string]any)
	return sc, ""
}

func TestCardResourceAndToolMeta(t *testing.T) {
	c := newMCP(t)
	_, init := c.raw("initialize", map[string]any{"protocolVersion": "2025-06-18"}, nil, "")
	caps := init["result"].(map[string]any)["capabilities"].(map[string]any)
	if caps["resources"] == nil || caps["extensions"].(map[string]any)["io.modelcontextprotocol/ui"] == nil {
		t.Fatalf("capabilities %v", caps)
	}
	_, list := c.raw("resources/list", nil, nil, "")
	rs := list["result"].(map[string]any)["resources"].([]any)
	if len(rs) != 1 || rs[0].(map[string]any)["uri"] != cardURI || rs[0].(map[string]any)["mimeType"] != cardMIME {
		t.Fatalf("resources %v", rs)
	}
	_, read := c.raw("resources/read", map[string]any{"uri": cardURI}, nil, "")
	ct := read["result"].(map[string]any)["contents"].([]any)[0].(map[string]any)
	if !strings.Contains(ct["text"].(string), "ui/initialize") || ct["mimeType"] != cardMIME {
		t.Fatalf("read %v", ct["mimeType"])
	}
	csp := ct["_meta"].(map[string]any)["ui"].(map[string]any)["csp"].(map[string]any)
	if len(csp["resourceDomains"].([]any)) != 1 {
		t.Fatalf("csp %v", csp)
	}
	if _, bad := c.raw("resources/read", map[string]any{"uri": "ui://other"}, nil, ""); bad["error"] == nil {
		t.Fatal("unknown resource should fail")
	}
	_, tl := c.raw("tools/list", nil, nil, "")
	seen := map[string]map[string]any{}
	for _, x := range tl["result"].(map[string]any)["tools"].([]any) {
		m := x.(map[string]any)
		if meta, ok := m["_meta"].(map[string]any); ok {
			seen[m["name"].(string)] = meta["ui"].(map[string]any)
		}
	}
	for _, n := range []string{"generate_images", "edit_image", "show_post", "show_queue"} {
		if seen[n]["resourceUri"] != cardURI || seen[n]["visibility"] != nil {
			t.Fatalf("%s meta %v", n, seen[n])
		}
	}
	if v := seen["studio_card"]["visibility"].([]any); len(v) != 1 || v[0] != "app" {
		t.Fatalf("studio_card must be app-only: %v", seen["studio_card"])
	}
}

func TestPostCardScheduleFlow(t *testing.T) {
	c := newMCP(t)
	created, ok := c.call("create_record", map[string]any{"type": "posts", "fields": map[string]any{"title": "Nike — First Step", "platform": "Instagram", "status": "Ready",
		"format": "Static", "notes": "FIRST STEP WINS.", "media": "https://drive.google.com/file/d/1om5FSm-Rf4GrpJZ0d61A2bY9_kCag9W-/view", "date": "2026-01-01", "time": "19:00"}})
	if !ok {
		t.Fatalf("create: %v", created)
	}
	id := created["created"].(map[string]any)["id"].(string)

	card, errText := c.cardCall("show_post", map[string]any{"post_id": id})
	if errText != "" || card["kind"] != "post" {
		t.Fatalf("show_post: %v %s", card, errText)
	}
	p := card["post"].(map[string]any)
	media := p["media"].([]any)
	if len(media) != 1 || !strings.Contains(media[0].(map[string]any)["thumb"].(string), "/c/") {
		t.Fatalf("media %v", media)
	}

	// A past time is refused; the post stays Ready.
	if _, e := c.cardCall("studio_card", map[string]any{"op": "schedule", "post_id": id}); !strings.Contains(e, "passed") {
		t.Fatalf("past schedule: %q", e)
	}
	tomorrow := time.Now().In(ist).AddDate(0, 0, 1).Format("2006-01-02")
	card, e := c.cardCall("studio_card", map[string]any{"op": "schedule", "post_id": id, "date": tomorrow, "time": "19:30", "caption": "FIRST STEP WINS.\n\nNew line."})
	if e != "" || card["post"].(map[string]any)["status"] != "Scheduled" || card["post"].(map[string]any)["caption"] != "FIRST STEP WINS.\n\nNew line." {
		t.Fatalf("schedule: %v %s", card, e)
	}
	card, e = c.cardCall("studio_card", map[string]any{"op": "unschedule", "post_id": id})
	if e != "" || card["post"].(map[string]any)["status"] != "Ready" {
		t.Fatalf("unschedule: %v %s", card, e)
	}
	if _, e = c.cardCall("studio_card", map[string]any{"op": "save_post", "post_id": id, "time": "25:00"}); e == "" {
		t.Fatal("bad time accepted")
	}
	q, e := c.cardCall("show_queue", nil)
	if e != "" || q["kind"] != "queue" || len(q["posts"].([]any)) != 1 {
		t.Fatalf("queue %v %s", q, e)
	}
	// update_record still can't schedule.
	if r, ok := c.call("update_record", map[string]any{"type": "posts", "id": id, "fields": map[string]any{"status": "Scheduled"}}); ok {
		t.Fatalf("update_record scheduled a post: %v", r)
	}
}

// setupServer is setup that also returns the server behind it.
func setupServer(t *testing.T) (env, *server) {
	var got *server
	newHook = func(s *server) { got = s }
	defer func() { newHook = nil }()
	e := setup(t)
	return e, got
}

func TestCardPictureSigned(t *testing.T) {
	e, s := setupServer(t)
	var buf bytes.Buffer
	img := image.NewRGBA(image.Rect(0, 0, 40, 50))
	img.Set(1, 1, color.RGBA{255, 0, 0, 255})
	_ = jpeg.Encode(&buf, img, nil)
	s.thumbs.put("1AbCdEfGhIjKlMnOp:"+"640", buf.Bytes())
	good := s.cardImg("1AbCdEfGhIjKlMnOp", false)
	path := good[strings.Index(good, "/c/"):]
	resp, err := http.Get(e.srv.URL + path)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("good link: %v %v", err, resp)
	}
	bad := strings.Replace(path, "/640.jpg", "/640.jpg", 1)
	parts := strings.Split(bad, "/")
	parts[4] = strings.Repeat("0", 32)
	resp, _ = http.Get(e.srv.URL + strings.Join(parts, "/"))
	if resp.StatusCode != 404 {
		t.Fatalf("bad signature served: %d", resp.StatusCode)
	}
}

func TestGenCardAndModelPictures(t *testing.T) {
	_, s := setupServer(t)
	var buf bytes.Buffer
	_ = jpeg.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1024, 1280)), nil)
	out := imgOut{Generation: coll.Rec{"_id": "g1", "model": "gpt-image-2", "quality": "medium"}, CostUSD: 0.05,
		Images: []imgFile{{Name: "a.jpg", ID: "1AbCdEfGhIjKlMnOp"}}, Data: []string{base64.StdEncoding.EncodeToString(buf.Bytes())}}
	card := s.genCard(out, "", "Nike")
	if card["kind"] != "gen" || len(card["images"].([]cardPic)) != 1 || card["campaign"] != "Nike" {
		t.Fatalf("card %v", card)
	}
	pics := s.modelPictures(out)
	if len(pics) != 1 {
		t.Fatal("no model picture")
	}
	raw, _ := base64.StdEncoding.DecodeString(pics[0])
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Height > 512 || cfg.Width > 512 {
		t.Fatalf("model picture %v %v", cfg, err)
	}
	if _, ok := s.thumbs.get("1AbCdEfGhIjKlMnOp:640"); !ok {
		t.Fatal("thumbnail cache not warmed")
	}
	res := s.genResult(out, map[string]any{"ok": true}, "", "Nike")
	ci := res.Card["images"].([]cardPic)
	if len(res.Images) != 1 || ci[0].Data != "data:image/jpeg;base64,"+res.Images[0] || ci[0].Thumb == "" {
		t.Fatalf("inline picture missing: %+v", ci)
	}
}
