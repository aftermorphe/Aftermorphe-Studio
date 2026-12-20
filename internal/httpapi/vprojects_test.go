package httpapi

import (
	"bufio"
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/eleven"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
	"github.com/aftermorphe/aftermorphe-studio/internal/render"
)

// fakeMuse is Meta's Model API: files, video jobs and their content.
type fakeMuse struct {
	*httptest.Server
	mu      sync.Mutex
	uploads int
	jobs    []map[string]any
	status  string
	content []byte
}

func newFakeMuse(t *testing.T) *fakeMuse {
	f := &fakeMuse{status: "in_progress", content: []byte("MP4DATA")}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.Method == "POST" && r.URL.Path == "/files":
			f.uploads++
			fmt.Fprintf(w, `{"id":"file-%d"}`, f.uploads)
		case r.Method == "POST" && r.URL.Path == "/videos":
			var b map[string]any
			_ = json.NewDecoder(r.Body).Decode(&b)
			f.jobs = append(f.jobs, b)
			fmt.Fprintf(w, `{"id":"video-%d","status":"queued"}`, len(f.jobs))
		case strings.HasSuffix(r.URL.Path, "/content"):
			w.Header().Set("Content-Type", "video/mp4")
			_, _ = w.Write(f.content)
		case strings.HasPrefix(r.URL.Path, "/videos/"):
			fmt.Fprintf(w, `{"id":%q,"status":%q,"progress":%d}`, strings.TrimPrefix(r.URL.Path, "/videos/"), f.status, map[string]int{"completed": 100}[f.status]+40)
		default:
			http.Error(w, "unexpected", 500)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func (e env) uploadAsset(t *testing.T, pid string, fields map[string]string, name, ctype string, data []byte) (*http.Response, []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	for k, v := range fields {
		_ = mw.WriteField(k, v)
	}
	h := map[string][]string{"Content-Disposition": {fmt.Sprintf(`form-data; name="file"; filename=%q`, name)}, "Content-Type": {ctype}}
	pw, _ := mw.CreatePart(h)
	_, _ = pw.Write(data)
	_ = mw.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/vp/"+pid+"/assets", &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Studio", "1")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	b, _ := io.ReadAll(resp.Body)
	_ = json.Unmarshal(b, &out)
	if resp.StatusCode != 201 {
		t.Logf("upload %s: %d %s", name, resp.StatusCode, b)
	}
	return resp, out
}

func TestVideoProjects(t *testing.T) {
	fm := newFakeMuse(t)
	el := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/voices":
			_, _ = w.Write([]byte(`{"voices":[{"voice_id":"v-stock","name":"Rachel","category":"premade"}]}`))
		case r.URL.Path == "/voices/add":
			_, _ = w.Write([]byte(`{"voice_id":"v-clone"}`))
		case strings.HasPrefix(r.URL.Path, "/text-to-speech/"):
			w.Header().Set("Content-Type", "audio/mpeg")
			_, _ = w.Write(bytes.Repeat([]byte("A"), 16000))
		}
	}))
	defer el.Close()
	e, fd := driveEnv(t, func(d *Deps) {
		d.Muse = &muse.Client{Key: func() string { return "k" }, Base: fm.URL}
		d.Eleven = &eleven.Client{Key: func() string { return "k" }, Base: el.URL}
	})

	resp, p := e.do(t, "POST", "/api/vp", map[string]any{"name": "Diwali launch", "client": "Internal", "ratio": "9:16"}, true)
	if resp.StatusCode != 201 || p["folder"] == nil || str(p["client"]) != "" {
		t.Fatalf("create %d %v", resp.StatusCode, p)
	}
	pid := p["_id"].(string)
	if got := fd.path(p["folder"].(string)); got != "Aftermorphe Studio/Aftermorphe/08 Video projects/Diwali launch" {
		t.Fatalf("folder %q", got)
	}
	if resp, _ := e.do(t, "POST", "/api/vp", map[string]any{"name": "X", "client": "Nobody Ltd"}, true); resp.StatusCode != 400 {
		t.Fatal("unknown client should be refused")
	}

	resp, a := e.uploadAsset(t, pid, map[string]string{"kind": "Character", "name": "Maya", "note": "the hero"}, "maya.png", "image/png", []byte("PNG"))
	if resp.StatusCode != 201 || a[0]["name"] != "Maya" || a[0]["kind"] != "Character" {
		t.Fatalf("upload %v", a)
	}
	if got := fd.path(a[0]["file"].(string)); !strings.HasSuffix(got, "Diwali launch/01 Characters/maya.png") {
		t.Fatalf("asset path %q", got)
	}
	maya := a[0]["_id"].(string)
	_, v := e.uploadAsset(t, pid, map[string]string{"kind": "Voice"}, "Sagnik voice.wav", "audio/wav", []byte("RIFF"))
	if v[0]["name"] != "sagnik-voice" {
		t.Fatalf("voice %v", v)
	}
	if resp, _ := e.uploadAsset(t, pid, map[string]string{"kind": "Product"}, "x.wav", "audio/wav", []byte("RIFF")); resp.StatusCode != 400 {
		t.Fatal("audio can't be a product")
	}
	_, a2 := e.uploadAsset(t, pid, map[string]string{"kind": "Product"}, "maya.png", "image/png", []byte("PNG2"))
	if a2[0]["name"] != "maya-2" {
		t.Fatalf("names should be unique: %v", a2[0]["name"])
	}
	if resp, _ := e.do(t, "PUT", "/api/vp/assets/"+a2[0]["_id"].(string), map[string]any{"name": "maya"}, true); resp.StatusCode != 409 {
		t.Fatal("duplicate name should be refused")
	}
	if resp, out := e.do(t, "PUT", "/api/vp/assets/"+a2[0]["_id"].(string), map[string]any{"name": "@Bottle"}, true); resp.StatusCode != 200 || out["name"] != "Bottle" {
		t.Fatalf("rename %d %v", resp.StatusCode, out)
	}

	// Media streams as stored (no gzip, so seeking works).
	req, _ := http.NewRequest("GET", e.srv.URL+"/api/vp/media/"+maya, nil)
	req.Header.Set("Accept-Encoding", "gzip")
	req.Header.Set("X-Studio", "1")
	mr, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	mb, _ := io.ReadAll(mr.Body)
	mr.Body.Close()
	if string(mb) != "PNG" || mr.Header.Get("Content-Type") != "image/png" || mr.Header.Get("Content-Encoding") != "" {
		t.Fatalf("media %q %v", mb, mr.Header)
	}

	shot := map[string]any{"prompt": "Maya from @maya holds @bottle and says hi in the voice of @sagnik-voice", "seconds": 8, "ratio": "9:16"}
	_, est := e.do(t, "POST", "/api/vp/"+pid+"/estimate", shot, true)
	if est["ok"] != true || est["cost"].(float64) != 0.64 || !strings.Contains(est["prompt"].(string), "@Image1 holds @Image2") || !strings.Contains(est["prompt"].(string), "@Audio1") {
		t.Fatalf("estimate %v", est)
	}
	if resp, out := e.do(t, "POST", "/api/vp/"+pid+"/shots", shot, true); resp.StatusCode != 409 || out["needsApproval"] != true {
		t.Fatalf("unapproved shot %d %v", resp.StatusCode, out)
	}
	shot["approved"] = true
	resp, s1 := e.do(t, "POST", "/api/vp/"+pid+"/shots", shot, true)
	if resp.StatusCode != 201 || s1["status"] != "Queued" || s1["job"] != "video-1" || s1["title"] != "Shot 1" {
		t.Fatalf("shot %d %v", resp.StatusCode, s1)
	}
	job := fm.jobs[0]
	if job["model"] != muse.Model || job["duration"].(float64) != 8 || len(job["reference_images"].([]any)) != 2 || len(job["reference_audios"].([]any)) != 1 || fm.uploads != 3 {
		t.Fatalf("job %v uploads %d", job, fm.uploads)
	}
	sid := s1["_id"].(string)
	_, s1 = e.do(t, "GET", "/api/vp/shots/"+sid, nil, true)
	if s1["status"] != "Rendering" {
		t.Fatalf("poll %v", s1)
	}
	fm.mu.Lock()
	fm.status = "completed"
	fm.mu.Unlock()
	_, s1 = e.do(t, "GET", "/api/vp/shots/"+sid, nil, true)
	if s1["status"] != "Done" || s1["asset"] == "" {
		t.Fatalf("done %v", s1)
	}
	if got := fd.path(s1["file"].(string)); !strings.Contains(got, "Diwali launch/08 Shots/") {
		t.Fatalf("shot saved to %q", got)
	}

	// The next shot reuses Meta's copies and continues from the first.
	resp, _ = e.do(t, "POST", "/api/vp/"+pid+"/shots", map[string]any{"prompt": "Continue seamlessly: @maya turns to camera", "seconds": 5, "ratio": "9:16", "after": sid, "approved": true}, true)
	if resp.StatusCode != 201 || fm.uploads != 3 || fm.jobs[1]["previous_video"].(map[string]any)["video_id"] != "video-1" {
		t.Fatalf("continue %d uploads %d job %v", resp.StatusCode, fm.uploads, fm.jobs[1])
	}
	// Nobody looks at the page: the scheduler's cron call finishes the shot.
	m := hmac.New(sha256.New, []byte(strings.Repeat("s", 32)))
	m.Write([]byte("cron|publish"))
	cr, err := e.c.Post(e.srv.URL+"/cron/publish/"+hex.EncodeToString(m.Sum(nil))[:32], "", nil)
	if err != nil {
		t.Fatal(err)
	}
	var cron map[string]any
	_ = json.NewDecoder(cr.Body).Decode(&cron)
	cr.Body.Close()
	if cron["shotsFinished"] != 1.0 {
		t.Fatalf("cron %v", cron)
	}
	if resp, _ := e.do(t, "POST", "/api/vp/"+pid+"/shots", map[string]any{"prompt": "@nobody waves", "seconds": 5, "ratio": "9:16", "approved": true}, true); resp.StatusCode != 400 {
		t.Fatal("unknown @name should be refused")
	}

	// Voices.
	_, vs := e.do(t, "GET", "/api/vp/voices", nil, true)
	if vs["eleven"] != true || len(vs["elevenVoices"].([]any)) != 1 {
		t.Fatalf("voices %v", vs)
	}
	if resp, _ := e.do(t, "POST", "/api/vp/assets/"+v[0]["_id"].(string)+"/clone", map[string]any{}, true); resp.StatusCode != 400 {
		t.Fatal("cloning needs consent")
	}
	if resp, out := e.do(t, "POST", "/api/vp/assets/"+v[0]["_id"].(string)+"/clone", map[string]any{"consent": true}, true); resp.StatusCode != 200 || out["voice"] != "v-clone" {
		t.Fatalf("clone %d %v", resp.StatusCode, out)
	}
	resp, vo := e.do(t, "POST", "/api/vp/"+pid+"/voiceover", map[string]any{"provider": "eleven", "voice": "v-clone", "text": "Light up this Diwali.", "name": "vo"}, true)
	if resp.StatusCode != 201 || vo["kind"] != "Voiceover" || vo["name"] != "vo" || vo["seconds"].(float64) != 1 {
		t.Fatalf("voiceover %d %v", resp.StatusCode, vo)
	}

	// Storyboard.
	if resp, _ := e.do(t, "PUT", "/api/vp/"+pid, map[string]any{"board": map[string]any{"items": []any{map[string]any{"asset": "nope"}}}}, true); resp.StatusCode != 400 {
		t.Fatal("unknown asset in storyboard")
	}
	if resp, _ := e.do(t, "PUT", "/api/vp/"+pid, map[string]any{"board": map[string]any{"items": []any{map[string]any{"asset": s1["asset"]}}, "voice": map[string]any{"asset": maya}}}, true); resp.StatusCode != 400 {
		t.Fatal("a picture can't be the voiceover")
	}
	board := map[string]any{"items": []any{map[string]any{"asset": s1["asset"], "caption": "Light up"}, map[string]any{"asset": maya, "seconds": 2}},
		"voice": map[string]any{"asset": vo["_id"], "volume": 1}, "end": map[string]any{"asset": maya, "seconds": 2}, "captions": true}
	resp, up := e.do(t, "PUT", "/api/vp/"+pid, map[string]any{"board": board, "status": "In progress"}, true)
	if resp.StatusCode != 200 || !strings.Contains(up["board"].(string), "Light up") {
		t.Fatalf("board %d %v", resp.StatusCode, up)
	}
	// Pasted into the prompt bar: named like Image mode's references.
	_, n1 := e.uploadAsset(t, pid, map[string]string{"kind": "Auto", "numbered": "1"}, "image.png", "image/png", []byte("P1"))
	_, n2 := e.uploadAsset(t, pid, map[string]string{"kind": "Auto", "numbered": "1"}, "image.png", "image/png", []byte("P2"))
	_, n3 := e.uploadAsset(t, pid, map[string]string{"kind": "Auto", "numbered": "1"}, "clip.wav", "audio/wav", []byte("RIFF"))
	if n1[0]["name"] != "Image1" || n2[0]["name"] != "Image2" || n3[0]["name"] != "Audio1" {
		t.Fatalf("numbered names %v %v %v", n1[0]["name"], n2[0]["name"], n3[0]["name"])
	}
	if _, est := e.do(t, "POST", "/api/vp/"+pid+"/estimate", map[string]any{"prompt": "@Image2 beside @image1", "seconds": 5, "ratio": "9:16"}, true); est["ok"] != true || est["prompt"] != "@Image1 beside @Image2" {
		t.Fatalf("Image1 names in a prompt: %v", est)
	}
	_, got := e.do(t, "GET", "/api/vp/"+pid, nil, true)
	if len(got["assets"].([]any)) != 9 || len(got["shots"].([]any)) != 2 {
		t.Fatalf("project %d assets, %d shots", len(got["assets"].([]any)), len(got["shots"].([]any)))
	}
}

// TestVideoRender renders a storyboard end to end with real media.
func TestVideoRender(t *testing.T) {
	if !render.Available() {
		t.Skip("no ffmpeg")
	}
	dir := t.TempDir()
	mk := func(name string, args ...string) []byte {
		p := filepath.Join(dir, name)
		if out, err := exec.Command("ffmpeg", append(append([]string{"-hide_banner", "-loglevel", "error", "-y"}, args...), p)...).CombinedOutput(); err != nil {
			t.Fatalf("%s: %v %s", name, err, out)
		}
		b, _ := os.ReadFile(p)
		return b
	}
	clip := mk("c.mp4", "-f", "lavfi", "-i", "testsrc2=s=720x1280:r=24:d=2", "-f", "lavfi", "-i", "sine=d=2", "-shortest", "-c:v", "libx264", "-pix_fmt", "yuv420p", "-c:a", "aac")
	png := mk("e.png", "-f", "lavfi", "-i", "color=c=blue:s=400x400", "-frames:v", "1")
	e, fd := driveEnv(t, nil)
	_, p := e.do(t, "POST", "/api/vp", map[string]any{"name": "Render test", "client": "", "ratio": "9:16"}, true)
	pid := p["_id"].(string)
	_, c := e.uploadAsset(t, pid, map[string]string{"kind": "Video", "seconds": "2"}, "clip.mp4", "video/mp4", clip)
	_, end := e.uploadAsset(t, pid, map[string]string{"kind": "Image"}, "end.png", "image/png", png)
	body, _ := json.Marshal(map[string]any{"board": map[string]any{"items": []any{map[string]any{"asset": c[0]["_id"], "caption": "Hello"}}, "end": map[string]any{"asset": end[0]["_id"], "seconds": 1}, "captions": true}})
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/vp/"+pid+"/render", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/x-ndjson")
	req.Header.Set("X-Studio", "1")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var last map[string]any
	sc := bufio.NewScanner(resp.Body)
	for sc.Scan() {
		last = map[string]any{}
		_ = json.Unmarshal(sc.Bytes(), &last)
	}
	if last["type"] != "result" {
		t.Fatalf("render ended with %v", last)
	}
	a := last["asset"].(map[string]any)
	if a["kind"] != "Render" || a["seconds"].(float64) < 2.8 || a["seconds"].(float64) > 3.3 {
		t.Fatalf("render asset %v", a)
	}
	if got := fd.path(a["file"].(string)); !strings.Contains(got, "Render test/09 Renders/Aftermorphe – Render test – final 9x16") {
		t.Fatalf("render saved to %q", got)
	}
}

// TestShotSavedOnce: a long prompt (over the 2,000-character description)
// still finishes, checking again never uploads again, and copies left by the
// old re-uploading bug are reduced to one.
func TestShotSavedOnce(t *testing.T) {
	fm := newFakeMuse(t)
	fm.status = "completed"
	e, fd := driveEnv(t, func(d *Deps) { d.Muse = &muse.Client{Key: func() string { return "k" }, Base: fm.URL} })
	_, p := e.do(t, "POST", "/api/vp", map[string]any{"name": "Ad", "client": ""}, true)
	pid := p["_id"].(string)
	e.uploadAsset(t, pid, map[string]string{"kind": "Product", "numbered": "1"}, "a.png", "image/png", []byte("PNG"))
	inShots := func() []string {
		var out []string
		for _, it := range fd.items {
			if strings.Contains(fd.path(it.ID), "Ad/08 Shots/") {
				out = append(out, it.Name)
			}
		}
		return out
	}
	long := "@Image1 on gold. " + strings.Repeat("Slow push-in, warm light. ", 120)
	_, s1 := e.do(t, "POST", "/api/vp/"+pid+"/shots", map[string]any{"prompt": long, "seconds": 20, "ratio": "9:16", "approved": true}, true)
	for range 3 {
		_, s1 = e.do(t, "GET", "/api/vp/shots/"+s1["_id"].(string), nil, true)
	}
	if s1["status"] != "Done" || s1["asset"] == nil {
		t.Fatalf("long-prompt shot %v", s1["status"])
	}
	if names := inShots(); len(names) != 1 || !strings.HasSuffix(names[0], "(video-1).mp4") {
		t.Fatalf("shots folder %v", names)
	}

	// The old bug's copies: one kept, the others binned, nothing uploaded.
	_, s2 := e.do(t, "POST", "/api/vp/"+pid+"/shots", map[string]any{"prompt": "@Image1 spins", "seconds": 5, "ratio": "9:16", "approved": true, "title": "Hero"}, true)
	folder := ""
	for _, it := range fd.items {
		if strings.HasSuffix(fd.path(it.ID), "Ad/08 Shots") {
			folder = it.ID
		}
	}
	for _, n := range []string{"Ad – Hero 2026-12-18 2237.mp4", "Ad – Hero 2026-12-18 2239.mp4", "Ad – Hero 2026-12-18 2240.mp4"} {
		fd.add(n, "video/mp4", []string{folder}, []byte("MP4"))
	}
	_, s2 = e.do(t, "GET", "/api/vp/shots/"+s2["_id"].(string), nil, true)
	if s2["status"] != "Done" {
		t.Fatalf("legacy shot %v", s2)
	}
	if names := inShots(); len(names) != 2 {
		t.Fatalf("after clean-up %v", names)
	}

	// Delete from the history: hidden, video binned, clip asset gone, cost kept.
	if resp, out := e.do(t, "POST", "/api/vp/shots/"+s2["_id"].(string)+"/remove", map[string]any{"trash": true}, true); resp.StatusCode != 200 || out["trashed"] != true {
		t.Fatalf("remove %d %v", resp.StatusCode, out)
	}
	if names := inShots(); len(names) != 1 {
		t.Fatalf("after delete %v", names)
	}
	_, got := e.do(t, "GET", "/api/vp/"+pid, nil, true)
	for _, x := range got["shots"].([]any) {
		if m := x.(map[string]any); m["_id"] == s2["_id"] && (m["hidden"] != true || m["cost"].(float64) == 0) {
			t.Fatalf("removed shot %v", m)
		}
	}
	for _, x := range got["assets"].([]any) {
		if x.(map[string]any)["_id"] == s2["asset"] {
			t.Fatal("clip asset should be gone")
		}
	}
}
