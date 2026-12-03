package httpapi

import "testing"

func TestCollectionsAndPublicSite(t *testing.T) {
	e := setup(t)
	if resp, _ := e.do(t, "GET", "/api/c/clients", nil, true); resp.StatusCode != 401 {
		t.Fatal("collections need sign-in")
	}
	e.login(t)
	resp, out := e.do(t, "POST", "/api/c/testimonials", map[string]any{"name": "Riya", "quote": "Leads doubled.", "rating": 5, "visible": true, "order": 2, "company": "Minted"}, true)
	if resp.StatusCode != 201 {
		t.Fatalf("create: %d %v", resp.StatusCode, out)
	}
	e.do(t, "POST", "/api/c/testimonials", map[string]any{"name": "Hidden", "quote": "x", "visible": false}, true)
	e.do(t, "POST", "/api/c/testimonials", map[string]any{"name": "Arjun", "quote": "Great.", "visible": true, "order": 1}, true)
	if resp, _ := e.do(t, "POST", "/api/c/testimonials", map[string]any{"quote": "no name"}, true); resp.StatusCode != 400 {
		t.Fatal("missing title must be 400")
	}
	if resp, _ := e.do(t, "POST", "/api/c/nope", map[string]any{}, true); resp.StatusCode != 404 {
		t.Fatal("unknown collection must be 404")
	}

	// Public feed: no sign-in, only visible items, in order, prices included.
	pub := setupClientless(e)
	resp, site := pub.do(t, "GET", "/api/public/site", nil, false)
	if resp.StatusCode != 200 {
		t.Fatalf("site: %d", resp.StatusCode)
	}
	ts := site["testimonials"].([]any)
	if len(ts) != 2 || ts[0].(map[string]any)["name"] != "Arjun" {
		t.Fatalf("visible testimonials in order: %v", ts)
	}
	if _, leaked := ts[0].(map[string]any)["_id"]; leaked {
		t.Fatal("internal fields must not be public")
	}
	pr := site["pricing"].(map[string]any)
	if pr["pk"].(map[string]any)["grow"].(map[string]any)["INR"] != 75000.0 {
		t.Fatalf("package prices: %v", pr["pk"])
	}
	if pr["of"].(map[string]any)["car1"].(map[string]any)["u"] != "" {
		t.Fatal("'once' maps to an empty unit for the site")
	}

	resp, all := e.do(t, "GET", "/api/c", nil, true)
	if resp.StatusCode != 200 || len(all["testimonials"].([]any)) != 3 || all["clients"] == nil {
		t.Fatalf("all: %d %v", resp.StatusCode, all["_errors"])
	}
}

// setupClientless returns e with a fresh cookie jar (a signed-out visitor).
func setupClientless(e env) env {
	c := *e.c
	c.Jar = newJar()
	return env{e.srv, &c, e.store, e.mail}
}
