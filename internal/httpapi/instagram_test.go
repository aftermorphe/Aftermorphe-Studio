package httpapi

import (
	"bytes"
	"encoding/json"
	"image/jpeg"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/integrations"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
)

// fakeGraph answers the Instagram publishing endpoints. Like Instagram, it
// downloads every image_url / video_url it's given.
type fakeGraph struct {
	*httptest.Server
	mu        sync.Mutex
	rewrite   func(string) string // public URL -> test server URL
	n         int
	params    []map[string]string
	fetched   []string // content types of downloaded media
	published int
	failMedia bool
}

func newFakeGraph(t *testing.T) *fakeGraph {
	g := &fakeGraph{}
	g.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		g.mu.Lock()
		defer g.mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/v25.0/")
		r.ParseForm()
		switch {
		case r.Method == "POST" && strings.HasSuffix(p, "/media"):
			got := map[string]string{}
			for k := range r.PostForm {
				got[k] = r.PostForm.Get(k)
			}
			g.params = append(g.params, got)
			for _, k := range []string{"image_url", "video_url", "cover_url"} {
				if u := got[k]; u != "" {
					res, err := http.Get(g.rewrite(u))
					if err != nil || res.StatusCode != 200 {
						w.WriteHeader(400)
						w.Write([]byte(`{"error":{"message":"media fetch failed","code":9004}}`))
						return
					}
					io.ReadAll(res.Body)
					res.Body.Close()
					g.fetched = append(g.fetched, res.Header.Get("Content-Type"))
				}
			}
			g.n++
			json.NewEncoder(w).Encode(map[string]string{"id": "c" + string(rune('0'+g.n))})
		case r.Method == "GET" && strings.HasPrefix(p, "c"):
			status := "FINISHED"
			if g.failMedia {
				status = "ERROR"
			}
			json.NewEncoder(w).Encode(map[string]string{"status_code": status, "status": "Error: unsupported aspect ratio"})
		case r.Method == "POST" && strings.HasSuffix(p, "/media_publish"):
			g.published++
			w.Write([]byte(`{"id":"1789000"}`))
		case p == "1789000":
			w.Write([]byte(`{"permalink":"https://www.instagram.com/p/ABC/"}`))
		case p == "18000000000000001": // a live carousel, for importing its end card
			w.Write([]byte(`{"media_type":"CAROUSEL_ALBUM","children":{"data":[{"media_type":"IMAGE","media_url":"` + g.URL + `/slide.jpg"},{"media_type":"IMAGE","media_url":"` + g.URL + `/slide.jpg"}]}}`))
		case r.URL.Path == "/slide.jpg":
			w.Header().Set("Content-Type", "image/jpeg")
			w.Write(testJPG)
		case strings.HasSuffix(p, "/content_publishing_limit"):
			w.Write([]byte(`{"data":[{"quota_usage":2,"config":{"quota_total":100}}]}`))
		case p == "17841400000000001":
			w.Write([]byte(`{"id":"17841400000000001","username":"aftermorphe","followers_count":12,"media_count":7}`))
		case strings.HasSuffix(p, "/media"):
			w.Write([]byte(`{"data":[]}`))
		default:
			w.Write([]byte(`{}`))
		}
	}))
	t.Cleanup(g.Close)
	return g
}

func igEnv(t *testing.T) (env, *memDrive, *fakeGraph, *integrations.Store) {
	g := newFakeGraph(t)
	keys := &integrations.Store{}
	oldPoll, oldClaim := meta.PollEvery, ClaimWait
	meta.PollEvery, ClaimWait = time.Millisecond, time.Millisecond
	t.Cleanup(func() { meta.PollEvery, ClaimWait = oldPoll, oldClaim })
	e, fd := driveEnv(t, func(d *Deps) {
		d.Keys = keys
		d.Meta = &meta.Client{TokenFunc: keys.Getter("meta", "token"), Base: g.URL, Version: "v25.0"}
	})
	g.rewrite = func(u string) string { return strings.Replace(u, "https://aftermorphe.test", e.srv.URL, 1) }
	keys.Set(t.Context(), "meta", map[string]string{"token": "EAAtest-system-user-token", "account": "17841400000000001"})
	return e, fd, g, keys
}

func TestPublishPostNowAndScheduled(t *testing.T) {
	e, fd, g, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	img := fd.add("ad.png", "image/png", []string{root.ID}, testPNG)
	img2 := fd.add("ad2.jpg", "image/jpeg", []string{root.ID}, testJPG)

	// A post with no media can't be published, and stays as it was.
	_, p := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Empty", "platform": "Instagram", "status": "Ready", "notes": "hi"}, true)
	resp, out := e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true)
	if resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "add images") {
		t.Fatalf("no media: %d %v", resp.StatusCode, out)
	}

	// Single image: PNG in Drive goes to Instagram as JPEG.
	_, p = e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Launch", "platform": "Instagram", "format": "Static", "status": "Ready",
		"notes": "We're live ✨ #aftermorphe", "media": "https://drive.google.com/file/d/" + img.ID + "/view", "ai": true}, true)
	resp, out = e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true)
	if resp.StatusCode != 200 {
		t.Fatalf("publish: %d %v", resp.StatusCode, out)
	}
	post := out["post"].(map[string]any)
	if post["status"] != "Posted" || post["link"] != "https://www.instagram.com/p/ABC/" || post["igId"] != "1789000" || (post["error"] != nil && post["error"] != "") {
		t.Fatalf("published post: %v", post)
	}
	if g.params[0]["caption"] != "We're live ✨ #aftermorphe" || g.params[0]["is_ai_generated"] != "true" || g.fetched[0] != "image/jpeg" {
		t.Fatalf("container: %v fetched %v", g.params[0], g.fetched)
	}
	if resp, out := e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true); resp.StatusCode != 400 || !strings.Contains(out["error"].(string), "already") {
		t.Fatalf("publish twice: %d %v", resp.StatusCode, out)
	}

	// Carousel, scheduled in the past: the cron link publishes it once.
	past := time.Now().In(ist).Add(-5 * time.Minute)
	_, c := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Carousel", "platform": "Instagram", "format": "Carousel", "status": "Scheduled",
		"notes": "Swipe →", "media": img.ID + "\n" + img2.ID, "date": past.Format("2006-01-02"), "time": past.Format("15:04")}, true)
	_, future := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Later", "platform": "Instagram", "status": "Scheduled",
		"notes": "soon", "media": img.ID, "date": past.AddDate(0, 0, 2).Format("2006-01-02"), "time": "09:00"}, true)
	srv := e.srv.URL
	resp, _ = http.Post(srv+"/cron/publish/wrong", "", nil)
	if resp.StatusCode != 404 {
		t.Fatalf("cron with a wrong key: %d", resp.StatusCode)
	}
	_, info := e.do(t, "GET", "/api/instagram", nil, true)
	cron := strings.Replace(info["cronURL"].(string), "https://aftermorphe.test", srv, 1)
	resp, _ = http.Post(cron, "", nil)
	var res map[string]any
	json.NewDecoder(resp.Body).Decode(&res)
	resp.Body.Close()
	if pubs, _ := res["published"].([]any); len(pubs) != 1 || pubs[0] != "Carousel" {
		t.Fatalf("cron run: %v", res)
	}
	last := g.params[len(g.params)-1]
	if last["media_type"] != "CAROUSEL" || strings.Count(last["children"], ",") != 1 {
		t.Fatalf("carousel container: %v", last)
	}
	_, all := e.do(t, "GET", "/api/c", nil, true)
	for _, r := range all["posts"].([]any) {
		rec := r.(map[string]any)
		switch rec["_id"] {
		case c["_id"]:
			if rec["status"] != "Posted" {
				t.Fatalf("carousel status: %v", rec)
			}
		case future["_id"]:
			if rec["status"] != "Scheduled" {
				t.Fatalf("future post status: %v", rec)
			}
		}
	}
	if prof, _ := info["profile"].(map[string]any); prof == nil || prof["username"] != "aftermorphe" {
		t.Fatalf("overview profile: %v", info)
	}
	if g.published != 2 {
		t.Fatalf("published %d posts, want 2 (the future one waits)", g.published)
	}

	// Media Instagram rejects: the post is marked Failed with the reason.
	g.failMedia = true
	_, bad := e.do(t, "POST", "/api/c/posts", map[string]any{"title": "Bad", "platform": "Instagram", "status": "Ready", "notes": "x", "media": img2.ID}, true)
	resp, out = e.do(t, "POST", "/api/posts/"+bad["_id"].(string)+"/publish", nil, true)
	if resp.StatusCode != 400 || out["post"].(map[string]any)["status"] != "Failed" || !strings.Contains(out["post"].(map[string]any)["error"].(string), "aspect ratio") {
		t.Fatalf("failed publish: %d %v", resp.StatusCode, out)
	}
}

func TestPublicMediaLinks(t *testing.T) {
	e, fd, _, _ := igEnv(t)
	img := fd.add("ad.png", "image/png", []string{"root"}, testPNG)
	s := &server{Deps: Deps{PublicURL: e.srv.URL}}
	s.Sessions.Secret = []byte(strings.Repeat("s", 32)) // same secret as the test server
	link := s.mediaLink(img.ID, false)
	res, err := http.Get(link)
	if err != nil || res.StatusCode != 200 || res.Header.Get("Content-Type") != "image/jpeg" {
		t.Fatalf("signed link: %v %v", err, res)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if _, err := jpeg.Decode(bytes.NewReader(b)); err != nil {
		t.Fatalf("not a JPEG: %v", err)
	}
	cut := strings.LastIndex(link, "/") - 1 // last character of the signature
	flip := "0"
	if link[cut] == '0' {
		flip = "1" // always change it, or the "wrong" signature would be the right one
	}
	for _, bad := range []string{
		strings.Replace(link, img.ID, "1drv000000000000000000009999", 1), // another file
		link[:cut] + flip + "/media.jpg",                                 // wrong signature
		strings.Replace(link, "/m/", "/m/1", 1),                          // changed expiry
	} {
		if res, _ := http.Get(bad); res.StatusCode != 404 {
			t.Fatalf("%s: %d", bad, res.StatusCode)
		}
	}
}

func TestDueAtAndMediaIDs(t *testing.T) {
	at, ok := dueAt(map[string]any{"date": "2026-12-24", "time": "9:05"})
	if !ok || at.Format("2006-01-02 15:04 MST") != "2026-12-24 09:05 IST" {
		t.Fatalf("dueAt: %v %v", at, ok)
	}
	if at, ok := dueAt(map[string]any{"date": "2026-12-24"}); !ok || at.Hour() != 10 {
		t.Fatalf("default time: %v", at)
	}
	if _, ok := dueAt(map[string]any{"date": "2026-12-24", "time": "25:00"}); ok {
		t.Fatal("bad time accepted")
	}
	ids := mediaIDs("https://drive.google.com/file/d/1AbCdEfGhIjKlMnOpQrStUvWx/view?usp=sharing\n\n1ZyXwVuTsRqPoNmLkJiHgFeDc\nhello")
	if len(ids) != 2 || ids[0] != "1AbCdEfGhIjKlMnOpQrStUvWx" || ids[1] != "1ZyXwVuTsRqPoNmLkJiHgFeDc" {
		t.Fatalf("mediaIDs: %v", ids)
	}
}

func TestReelCover(t *testing.T) {
	e, fd, g, _ := igEnv(t)
	root := fd.add("Aftermorphe Studio", google.FolderMime, []string{"root"}, nil)
	vid := fd.add("reel.mp4", "video/mp4", []string{root.ID}, []byte("fake mp4"))
	cover := fd.add("cover.png", "image/png", []string{root.ID}, testPNG)
	publish := func(fields map[string]any) (int, map[string]any) {
		t.Helper()
		base := map[string]any{"title": "Reel", "platform": "Instagram", "format": "Reel", "status": "Ready", "notes": "Watch", "media": vid.ID}
		for k, v := range fields {
			base[k] = v
		}
		_, p := e.do(t, "POST", "/api/c/posts", base, true)
		resp, out := e.do(t, "POST", "/api/posts/"+p["_id"].(string)+"/publish", nil, true)
		return resp.StatusCode, out
	}

	// An image cover: sent as cover_url, which Instagram fetches as a JPEG.
	if code, out := publish(map[string]any{"cover": "https://drive.google.com/file/d/" + cover.ID + "/view", "coverAt": 4}); code != 200 {
		t.Fatalf("image cover: %d %v", code, out)
	}
	last := g.params[len(g.params)-1]
	if last["media_type"] != "REELS" || !strings.HasSuffix(last["cover_url"], "/cover.jpg") || last["thumb_offset"] != "" {
		t.Fatalf("container with an image cover: %v", last)
	}
	if g.fetched[len(g.fetched)-1] != "image/jpeg" {
		t.Fatalf("cover fetched as %v", g.fetched)
	}

	// A frame of the video: thumb_offset in milliseconds.
	if code, out := publish(map[string]any{"coverAt": 3.2}); code != 200 {
		t.Fatalf("frame cover: %d %v", code, out)
	}
	if last = g.params[len(g.params)-1]; last["thumb_offset"] != "3200" || last["cover_url"] != "" {
		t.Fatalf("container with a frame cover: %v", last)
	}

	// No cover: Instagram picks.
	publish(nil)
	if last = g.params[len(g.params)-1]; last["thumb_offset"] != "" || last["cover_url"] != "" {
		t.Fatalf("container without a cover: %v", last)
	}

	// A video can't be the cover; nothing is sent.
	n := len(g.params)
	if code, out := publish(map[string]any{"cover": vid.ID}); code != 400 || !strings.Contains(out["error"].(string), "JPEG or PNG") {
		t.Fatalf("video as cover: %d %v", code, out)
	}
	if len(g.params) != n {
		t.Fatal("a post with a bad cover reached Instagram")
	}

	// The cover picker can play the video, and only video.
	resp, err := e.c.Get(e.srv.URL + "/api/media/video/" + vid.ID)
	if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != "video/mp4" {
		t.Fatalf("video preview: %v %v", err, resp)
	}
	resp.Body.Close()
	if resp, _ := e.c.Get(e.srv.URL + "/api/media/video/" + cover.ID); resp.StatusCode != 415 {
		t.Fatalf("image through the video preview: %d", resp.StatusCode)
	}
}
