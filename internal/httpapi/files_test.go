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

// TestMediaBrowse: the post editor can pick images and videos from any
// folder in the Studio folder, and nothing outside it.
func TestMediaBrowse(t *testing.T) {
	e, fd, _, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	sheets := fd.add("AI Character Sheets", google.FolderMime, []string{root.ID}, nil)
	pic := fd.add("maya sheet.jpg", "image/jpeg", []string{sheets.ID}, testJPG)
	fd.add("reel.mp4", "video/mp4", []string{sheets.ID}, []byte("MP4"))
	fd.add("notes.pdf", "application/pdf", []string{sheets.ID}, []byte("%PDF"))
	outside := fd.add("Private", google.FolderMime, []string{"root"}, nil)

	_, top := e.do(t, "GET", "/api/media/browse", nil, true)
	if len(top["folders"].([]any)) != 1 || len(top["files"].([]any)) != 0 {
		t.Fatalf("top: %v", top)
	}
	_, in := e.do(t, "GET", "/api/media/browse?folder="+sheets.ID, nil, true)
	if len(in["files"].([]any)) != 2 || len(in["path"].([]any)) != 2 {
		t.Fatalf("folder: %v", in)
	}
	if resp, _ := e.do(t, "GET", "/api/images/thumb/"+pic.ID, nil, true); resp.StatusCode != 200 {
		t.Fatalf("thumbnail of a browsed file: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/api/media/browse?folder="+outside.ID, nil, true); resp.StatusCode != 404 {
		t.Fatalf("outside the Studio folder: %d", resp.StatusCode)
	}
}

// TestFolderRename: own folders can be renamed; folders Studio finds by name
// (brand areas, prospects' folders, standard subfolders) can't.
func TestFolderRename(t *testing.T) {
	e, fd, _, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	own := fd.add("Aftermorphe", google.FolderMime, []string{root.ID}, nil)
	imgs := fd.add("02 Images", google.FolderMime, []string{own.ID}, nil)
	pros := fd.add("Prospects", google.FolderMime, []string{root.ID}, nil)
	acme := fd.add("Acme", google.FolderMime, []string{pros.ID}, nil)
	sheets := fd.add("AI Character Sheets", google.FolderMime, []string{root.ID}, nil)

	_, top := e.do(t, "GET", "/api/google/browse", nil, true)
	locked := top["locked"].(map[string]any)
	if locked[own.ID] == nil || locked[pros.ID] == nil || locked[sheets.ID] != nil {
		t.Fatalf("locked %v", locked)
	}
	if resp, f := e.do(t, "POST", "/api/google/folders/"+sheets.ID+"/rename", map[string]any{"name": "Character sheets 2027"}, true); resp.StatusCode != 200 || f["name"] != "Character sheets 2027" {
		t.Fatalf("rename %d %v", resp.StatusCode, f)
	}
	for _, id := range []string{own.ID, imgs.ID, acme.ID} {
		if resp, _ := e.do(t, "POST", "/api/google/folders/"+id+"/rename", map[string]any{"name": "Whatever"}, true); resp.StatusCode != 409 {
			t.Fatalf("protected %s: %d", id, resp.StatusCode)
		}
	}
	if resp, _ := e.do(t, "POST", "/api/google/folders/"+sheets.ID+"/rename", map[string]any{"name": "Prospects"}, true); resp.StatusCode != 409 {
		t.Fatalf("taking a Studio name: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/api/google/folders/"+root.ID+"/rename", map[string]any{"name": "X"}, true); resp.StatusCode != 400 {
		t.Fatalf("the Studio folder: %d", resp.StatusCode)
	}
}
