package httpapi

import (
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

func TestEndCardImportAndPublish(t *testing.T) {
	e, fd, g, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	img := fd.add("ad.jpg", "image/jpeg", []string{root.ID}, testJPG)

	if _, out := e.do(t, "GET", "/api/instagram/endcard", nil, true); out["set"] != false {
		t.Fatalf("no end card yet: %v", out)
	}
	// Slide 2 of a live post becomes the end card, saved in 01 Brand assets.
	resp, out := e.do(t, "POST", "/api/instagram/endcard", map[string]any{"media": "18000000000000001", "slide": 2}, true)
	if resp.StatusCode != 200 || out["set"] != true || !strings.HasPrefix(out["name"].(string), "End card") {
		t.Fatalf("import: %d %v", resp.StatusCode, out)
	}
	card := out["id"].(string)
	if resp, out := e.do(t, "POST", "/api/instagram/endcard", map[string]any{"media": "18000000000000001", "slide": 5}, true); resp.StatusCode == 200 {
		t.Fatalf("slide past the end: %v", out)
	}

	// A single image with "Add end card" goes out as a two-slide carousel ending with the card.
	_, p := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "PUMA", "platform": "Instagram", "format": "Static", "status": "Ready",
		"notes": "Faster than the moment.", "media": img.ID, "ai": true, "endCard": true}, true)
	resp, out = e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true)
	if resp.StatusCode != 200 {
		t.Fatalf("publish: %d %v", resp.StatusCode, out)
	}
	last := g.params[len(g.params)-1]
	if last["media_type"] != "CAROUSEL" || strings.Count(last["children"], ",") != 1 || last["is_ai_generated"] != "true" {
		t.Fatalf("carousel with end card: %v", last)
	}
	if !strings.Contains(g.params[len(g.params)-2]["image_url"], card) {
		t.Fatalf("the end card should be the last slide: %v", g.params)
	}

	// Without the tick, or for a reel, nothing is added.
	n := len(g.params)
	_, p = e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Plain", "platform": "Instagram", "status": "Ready", "notes": "x", "media": img.ID}, true)
	e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true)
	if len(g.params)-n != 1 {
		t.Fatalf("no end card wanted: %v", g.params[n:])
	}
}
