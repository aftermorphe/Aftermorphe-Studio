package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
)

// putChunk sends one piece of a big upload.
func (e env) putChunk(t *testing.T, ticket string, off int64, data []byte) (*http.Response, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("PUT", fmt.Sprintf("%s/api/uploads/chunk?offset=%d", e.srv.URL, off), bytes.NewReader(data))
	req.Header.Set("X-Studio", "1")
	req.Header.Set("X-Upload-Ticket", ticket)
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func (e env) uploadStatusOf(t *testing.T, ticket string) map[string]any {
	t.Helper()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/uploads/status", nil)
	req.Header.Set("X-Studio", "1")
	req.Header.Set("X-Upload-Ticket", ticket)
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return out
}

// bigFile is n bytes that differ from piece to piece, so a piece out of
// place would show.
func bigFile(n int) []byte {
	b := make([]byte, n)
	for i := range b {
		b[i] = byte(i*7 + i/google.ChunkSize)
	}
	return b
}

func TestBigUploadInPieces(t *testing.T) {
	e, fd := driveEnv(t, nil)
	data := bigFile(2*google.ChunkSize + 12345) // three pieces, the last one short

	resp, st := e.do(t, "POST", "/api/uploads", map[string]any{"target": "files", "name": "Final edit.mp4", "mime": "video/mp4", "size": len(data)}, true)
	if resp.StatusCode != 200 || st["ticket"] == "" || st["chunk"] != float64(google.ChunkSize) {
		t.Fatalf("start %d %v", resp.StatusCode, st)
	}
	tk := st["ticket"].(string)

	// A piece of the wrong size, a changed ticket, or an offset past the end are refused.
	if r, _ := e.putChunk(t, tk, 0, data[:1000]); r.StatusCode != 400 {
		t.Fatalf("short piece: %d", r.StatusCode)
	}
	if r, _ := e.putChunk(t, tk[:len(tk)-2]+"AA", 0, data[:google.ChunkSize]); r.StatusCode != 400 {
		t.Fatalf("changed ticket: %d", r.StatusCode)
	}
	if r, _ := e.putChunk(t, tk, int64(len(data)), []byte("x")); r.StatusCode != 400 {
		t.Fatalf("past the end: %d", r.StatusCode)
	}

	r, out := e.putChunk(t, tk, 0, data[:google.ChunkSize])
	if r.StatusCode != 200 || out["next"] != float64(google.ChunkSize) {
		t.Fatalf("piece 1: %d %v", r.StatusCode, out)
	}
	// After a dropped answer the browser asks where to carry on.
	if got := e.uploadStatusOf(t, tk); got["next"] != float64(google.ChunkSize) {
		t.Fatalf("status %v", got)
	}
	if r, out = e.putChunk(t, tk, google.ChunkSize, data[google.ChunkSize:2*google.ChunkSize]); out["next"] != float64(2*google.ChunkSize) {
		t.Fatalf("piece 2: %d %v", r.StatusCode, out)
	}
	r, out = e.putChunk(t, tk, 2*google.ChunkSize, data[2*google.ChunkSize:])
	if r.StatusCode != 201 || out["done"] != true {
		t.Fatalf("last piece: %d %v", r.StatusCode, out)
	}
	it := fd.find("Final edit.mp4")
	if it == nil || !bytes.Equal(it.Data, data) {
		t.Fatal("the file on Drive isn't the one sent")
	}
	if got := fd.path(it.Parents[0]); got != "Aftermorphe Studio/Aftermorphe/03 Videos" {
		t.Fatalf("saved in %q", got)
	}
}

func TestBigUploadChecks(t *testing.T) {
	e, _ := driveEnv(t, nil)
	cases := []map[string]any{
		{"target": "files", "name": "huge.mov", "size": MaxBigUpload + 1},
		{"target": "files", "name": "empty.mov", "size": 0},
		{"target": "nowhere", "name": "a.mov", "size": 10},
		{"target": "client", "client": "nope", "name": "a.mov", "size": 10},
		{"target": "vp", "project": "nope", "name": "a.mov", "size": 10},
	}
	for _, c := range cases {
		if r, out := e.do(t, "POST", "/api/uploads", c, true); r.StatusCode < 400 {
			t.Errorf("%v: %d %v", c, r.StatusCode, out)
		}
	}
	if r, _ := e.putChunk(t, "not-a-ticket", 0, []byte("x")); r.StatusCode != 400 {
		t.Fatalf("bad ticket: %d", r.StatusCode)
	}
}

func TestBigUploadToVideoProject(t *testing.T) {
	fm := newFakeMuse(t)
	e, fd := driveEnv(t, func(d *Deps) { d.Muse = &muse.Client{Key: func() string { return "k" }, Base: fm.URL} })
	_, p := e.do(t, "POST", "/api/vp", map[string]any{"name": "Launch", "client": "Internal", "ratio": "9:16"}, true)
	pid := p["_id"].(string)

	// A picture can't be uploaded as a voice.
	if r, _ := e.do(t, "POST", "/api/uploads", map[string]any{"target": "vp", "project": pid, "kind": "Voice", "name": "a.png", "mime": "image/png", "size": 10}, true); r.StatusCode != 400 {
		t.Fatalf("wrong kind: %d", r.StatusCode)
	}

	data := bigFile(google.ChunkSize + 99)
	_, st := e.do(t, "POST", "/api/uploads", map[string]any{"target": "vp", "project": pid, "kind": "Auto", "numbered": true, "name": "clip.mp4", "mime": "video/mp4", "size": len(data)}, true)
	tk := st["ticket"].(string)
	e.putChunk(t, tk, 0, data[:google.ChunkSize])
	r, out := e.putChunk(t, tk, google.ChunkSize, data[google.ChunkSize:])
	a, _ := out["asset"].(map[string]any)
	if r.StatusCode != 201 || a == nil || a["name"] != "Video1" || a["kind"] != "Video" {
		t.Fatalf("finish %d %v", r.StatusCode, out)
	}
	if got := fd.path(fd.find("clip.mp4").Parents[0]); !strings.HasSuffix(got, "08 Video projects/Launch/"+vpFolderFor("Video")) {
		t.Fatalf("saved in %q", got)
	}
	// Asking again after it finished doesn't add it twice.
	if got := e.uploadStatusOf(t, tk); got["error"] == nil && got["asset"] != nil {
		if got["asset"].(map[string]any)["_id"] != a["_id"] {
			t.Fatal("the upload was added to the project twice")
		}
	}
	_, proj := e.do(t, "GET", "/api/vp/"+pid, nil, false)
	if n := len(proj["assets"].([]any)); n != 1 {
		t.Fatalf("%d assets", n)
	}
}
