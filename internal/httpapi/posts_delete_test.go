package httpapi

import (
	"strings"
	"testing"
)

func TestDeletePost(t *testing.T) {
	e, _, _, _ := igEnv(t)
	_, p := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Old idea", "platform": "Instagram", "status": "Ready", "notes": "hi"}, true)
	id := p["_id"].(string)
	if resp, out := e.do(t, "DELETE", "/api/c/posts/"+id, nil, true); resp.StatusCode != 200 {
		t.Fatalf("delete: %d %v", resp.StatusCode, out)
	}
	if resp, _ := e.do(t, "DELETE", "/api/c/posts/"+id, nil, true); resp.StatusCode != 404 {
		t.Fatalf("delete twice: %d", resp.StatusCode)
	}

	// A post that is being published can't be deleted.
	_, p = e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Going out", "platform": "Instagram", "status": "Publishing"}, true)
	resp, out := e.do(t, "DELETE", "/api/c/posts/"+p["_id"].(string), nil, true)
	if resp.StatusCode != 409 || !strings.Contains(out["error"].(string), "being published") {
		t.Fatalf("publishing: %d %v", resp.StatusCode, out)
	}
}
