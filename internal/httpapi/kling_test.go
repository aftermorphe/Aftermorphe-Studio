package httpapi

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/kling"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
)

// fakeKling is Kling's API: every started task finishes when done is set.
type fakeKling struct {
	*httptest.Server
	mu    sync.Mutex
	paths []string
	jobs  []map[string]any
	done  bool
}

func newFakeKling(t *testing.T) *fakeKling {
	f := &fakeKling{}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == "POST":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			f.paths, f.jobs = append(f.paths, r.URL.Path), append(f.jobs, b)
			fmt.Fprintf(w, `{"code":0,"data":{"id":"task-%d"}}`, len(f.jobs))
		case r.URL.Path == "/tasks":
			id := r.URL.Query().Get("task_ids")
			if !f.done {
				fmt.Fprintf(w, `{"code":0,"data":[{"id":%q,"status":"processing"}]}`, id)
				return
			}
			fmt.Fprintf(w, `{"code":0,"data":[{"id":%q,"status":"succeeded","outputs":[{"type":"video","id":"out-%s","url":"%s/file.mp4"}]}]}`, id, id, f.URL)
		default:
			_, _ = w.Write([]byte("MP4DATA"))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestKlingShots(t *testing.T) {
	fk, fm := newFakeKling(t), newFakeMuse(t)
	e, _ := driveEnv(t, func(d *Deps) {
		d.Kling = &kling.Client{Key: func() string { return "k" }, Base: fk.URL}
		d.Muse = &muse.Client{Key: func() string { return "k" }, Base: fm.URL}
	})
	_, p := e.do(t, "POST", "/api/vp", map[string]any{"name": "Kling", "client": ""}, true)
	pid := p["_id"].(string)
	var pic bytes.Buffer
	_ = png.Encode(&pic, image.NewRGBA(image.Rect(0, 0, 400, 400)))
	for _, n := range []string{"one", "two", "three"} {
		e.uploadAsset(t, pid, map[string]string{"kind": "Product", "name": n}, n+".png", "image/png", pic.Bytes())
	}
	e.uploadAsset(t, pid, map[string]string{"kind": "Voice", "name": "voice"}, "v.wav", "audio/wav", []byte("RIFF"))
	shot := func(model, prompt string, secs int) map[string]any {
		return map[string]any{"model": model, "prompt": prompt, "seconds": secs, "ratio": "9:16", "approved": true}
	}
	shots := "/api/vp/" + pid + "/shots"

	// What a model can't take is refused before anything is paid for.
	for _, bad := range []map[string]any{shot("kling-9", "x", 5), shot("kling-4.0-flash", "x", 21), shot("kling-4.5-draft", "@one @two @three", 5), shot("kling-4.0", "hi in @voice", 5)} {
		if _, out := e.do(t, "POST", "/api/vp/"+pid+"/estimate", bad, true); out["ok"] != false {
			t.Fatalf("%v: %v", bad, out)
		}
	}
	unapproved := shot("kling-4.5-draft", "A wave", 10)
	delete(unapproved, "approved")
	if resp, out := e.do(t, "POST", shots, unapproved, true); resp.StatusCode != 409 || out["needsApproval"] != true {
		t.Fatalf("unapproved %d %v", resp.StatusCode, out)
	}
	if len(fk.jobs) != 0 {
		t.Fatal("nothing should have been sent yet")
	}

	resp, d := e.do(t, "POST", shots, shot("kling-4.5-draft", "@one spins", 10), true)
	if resp.StatusCode != 201 || d["model"] != "kling-4.5-draft" || d["cost"] != 0.66 || fk.paths[0] != "/image-to-video/kling-4.5-preview" {
		t.Fatalf("draft %d %v %v", resp.StatusCode, d, fk.paths)
	}
	frame := fk.jobs[0]["contents"].([]any)[1].(map[string]any)
	if frame["url"] != base64.StdEncoding.EncodeToString(pic.Bytes()) {
		t.Fatal("the picture should go as plain base64")
	}
	did := d["_id"].(string)
	if _, d = e.do(t, "GET", "/api/vp/shots/"+did, nil, true); d["status"] != "Rendering" {
		t.Fatalf("poll %v", d)
	}
	final := "/api/vp/shots/" + did + "/final"
	if resp, _ := e.do(t, "POST", final, map[string]any{"approved": true}, true); resp.StatusCode != 400 {
		t.Fatal("an unfinished draft has no final")
	}
	fk.mu.Lock()
	fk.done = true
	fk.mu.Unlock()
	if _, d = e.do(t, "GET", "/api/vp/shots/"+did, nil, true); d["status"] != "Done" || d["draft"] != "out-task-1" || str(d["draftUntil"]) == "" {
		t.Fatalf("done %v", d)
	}

	// Draft → final: asks first, and only once.
	if resp, out := e.do(t, "POST", final, map[string]any{}, true); resp.StatusCode != 409 || out["cost"] != 2.46 {
		t.Fatalf("final unapproved %d %v", resp.StatusCode, out)
	}
	resp, f := e.do(t, "POST", final, map[string]any{"approved": true}, true)
	if resp.StatusCode != 201 || f["from"] != did || f["model"] != kling.FinalID || fk.jobs[1]["draft_id"] != "out-task-1" {
		t.Fatalf("final %d %v", resp.StatusCode, f)
	}
	if resp, _ := e.do(t, "POST", final, map[string]any{"approved": true}, true); resp.StatusCode != 409 || len(fk.jobs) != 2 {
		t.Fatal("a second final shouldn't be paid for")
	}

	// Muse can continue a Kling shot: it gets the file, not Kling's job id.
	after := shot("muse", "Continue seamlessly", 5)
	after["after"] = did
	if resp, out := e.do(t, "POST", shots, after, true); resp.StatusCode != 201 || fm.jobs[0]["previous_video"].(map[string]any)["file_id"] == nil {
		t.Fatalf("continue %d %v %v", resp.StatusCode, out, fm.jobs)
	}
	after["model"] = "kling-4.0"
	if _, out := e.do(t, "POST", "/api/vp/"+pid+"/estimate", after, true); out["ok"] != false || !strings.Contains(str(out["error"]), "continue") {
		t.Fatalf("Kling can't continue: %v", out)
	}
}
