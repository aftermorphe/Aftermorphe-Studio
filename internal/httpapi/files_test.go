package httpapi

import (
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

func TestFilesBrowseAndTidy(t *testing.T) {
	e, fd, _, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	fd.add("Audit data – Tallyfield @tallyfield – 2026-12-05 2241.json", "application/json", []string{root.ID}, []byte("{}"))
	fd.add("Instagram ads audit tallyfield.pptx", "application/vnd.openxmlformats-officedocument.presentationml.presentation", []string{root.ID}, []byte("x"))
	fd.add("photo.jpg", "image/jpeg", []string{root.ID}, testJPG)

	_, top := e.do(t, "GET", "/api/google/browse", nil, true)
	if top["loose"].(float64) != 3 {
		t.Fatalf("loose: %v", top)
	}
	resp, out := e.do(t, "POST", "/api/google/tidy", nil, true)
	if resp.StatusCode != 200 || len(out["moved"].([]any)) != 3 {
		t.Fatalf("tidy: %d %v", resp.StatusCode, out)
	}
	tos := ""
	for _, m := range out["moved"].([]any) {
		tos += m.(map[string]any)["to"].(string) + "|"
	}
	if !strings.Contains(tos, "Tallyfield / 06 Audits") || !strings.Contains(tos, "Aftermorphe / 02 Images") || !strings.Contains(tos, "Aftermorphe / 06 Audits") {
		t.Fatalf("targets: %s", tos)
	}
	_, top = e.do(t, "GET", "/api/google/browse", nil, true)
	if top["loose"].(float64) != 0 {
		t.Fatalf("still loose: %v", top)
	}
	// Folders first; open Prospects/Tallyfield/06 Audits and see the file with its path.
	var prospects string
	for _, it := range top["items"].([]any) {
		m := it.(map[string]any)
		if m["name"] == "Prospects" {
			prospects = m["id"].(string)
		}
	}
	_, p := e.do(t, "GET", "/api/google/browse?folder="+prospects, nil, true)
	if len(p["path"].([]any)) != 2 || len(p["items"].([]any)) != 1 {
		t.Fatalf("prospects: %v", p)
	}
	// A new folder inside, and nothing outside the Studio folder.
	if resp, _ := e.do(t, "POST", "/api/google/folders", map[string]any{"parent": prospects, "name": "Reels / January"}, true); resp.StatusCode != 201 {
		t.Fatalf("new folder: %d", resp.StatusCode)
	}
	outside := fd.add("Elsewhere", google.FolderMime, []string{"root"}, nil)
	if resp, _ := e.do(t, "GET", "/api/google/browse?folder="+outside.ID, nil, true); resp.StatusCode != 404 {
		t.Fatalf("outside folder: %d", resp.StatusCode)
	}
}
