package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/aftermorphe/aftermorphe-studio/internal/ai"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

// fakeDrive is just enough of Google OAuth + Drive for audits: a token,
// the Studio folder, multipart uploads and downloads.
type fakeDrive struct {
	*httptest.Server
	mu    sync.Mutex
	files map[string][]byte
	names map[string]string
}

func newFakeDrive(t *testing.T) *fakeDrive {
	f := &fakeDrive{files: map[string][]byte{}, names: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch {
		case r.URL.Path == "/token":
			w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
		case r.URL.Path == "/drive/files" && r.Method == "GET":
			w.Write([]byte(`{"files":[{"id":"folder"}]}`))
		case r.URL.Path == "/upload/files":
			_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
			mr := multipart.NewReader(r.Body, params["boundary"])
			var meta struct{ Name string }
			p, _ := mr.NextPart()
			json.NewDecoder(p).Decode(&meta)
			p, _ = mr.NextPart()
			b, _ := io.ReadAll(p)
			id := fmt.Sprintf("f%d", len(f.files)+1)
			f.files[id], f.names[id] = b, meta.Name
			json.NewEncoder(w).Encode(map[string]string{"id": id, "name": meta.Name, "webViewLink": "https://drive/" + id})
		case strings.HasPrefix(r.URL.Path, "/drive/files/") && r.URL.Query().Get("alt") == "media":
			b, ok := f.files[strings.TrimPrefix(r.URL.Path, "/drive/files/")]
			if !ok {
				w.WriteHeader(404)
				return
			}
			w.Write(b)
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func fakeClaude(t *testing.T, reply string, got *string) *httptest.Server {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got = string(b)
		json.NewEncoder(w).Encode(map[string]any{"content": []any{map[string]any{"type": "text", "text": reply}}})
	}))
	t.Cleanup(s.Close)
	return s
}

const testIG = "Post ID,Account username,Description,Publish time,Permalink,Post type,Views,Reach,Likes,Shares,Comments,Saves\n" +
	"1,tallyfield,Which phone is worth it?,12/01/2026 19:30,https://instagram.com/reel/1,IG reel,5400,4000,300,40,25,90\n" +
	"2,tallyfield,Comment LINK for the list,12/02/2026 10:00,https://instagram.com/p/2,IG carousel,2100,1500,120,10,8,60\n" +
	"3,tallyfield,Morning,12/03/2026 08:00,https://instagram.com/p/3,IG image,700,500,20,1,2,3\n"

func TestAuditEndToEnd(t *testing.T) {
	drive := newFakeDrive(t)
	var prompt string
	claude := fakeClaude(t, `{"headline":"Reels carry @tallyfield","summary":"Reels reach most.","working":[{"title":"Reels","detail":"4,000 reach"}],"notWorking":[{"title":"Images","detail":"500 reach"}],"recommendations":[{"priority":"High","title":"Three reels a week","detail":"d","impact":"reach"}],"plan":[{"label":"Week 1","items":["Film 3 reels"]}]}`, &prompt)
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: drive.URL + "/token", DriveURL: drive.URL + "/drive", UploadURL: drive.URL + "/upload"}
		d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "a@b.co", Scopes: "drive.file"})
		d.AI = &ai.Client{Key: "k", Model: "claude-test", Base: claude.URL}
	})
	e.login(t)

	resp, out := e.do(t, "POST", "/api/audits/new", map[string]any{"client": "Tallyfield", "handle": "@tallyfield"}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("new: %d %v", resp.StatusCode, out)
	}
	a := out["audit"].(map[string]any)
	id, tok := a["_id"].(string), a["token"].(string)
	if len(tok) < 20 || a["status"] != "Waiting for data" || a["handle"] != "tallyfield" {
		t.Fatalf("audit %v", a)
	}

	// The client's page: the checklist, without signing in.
	pub := func() string {
		res, err := http.Get(e.srv.URL + "/a/" + tok)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		if res.StatusCode != 200 || res.Header.Get("X-Robots-Tag") == "" {
			t.Fatalf("public page: %d", res.StatusCode)
		}
		return string(b)
	}
	if p := pub(); !strings.Contains(p, "Give Aftermorphe read-only access") || !strings.Contains(p, "upload your exports") {
		t.Fatal("intake page missing its two options")
	}
	if res, _ := http.Get(e.srv.URL + "/a/not-a-real-token-123456"); res.StatusCode != 404 {
		t.Fatalf("unknown token: %d", res.StatusCode)
	}

	// The client says they shared access, then uploads their export.
	res, _ := http.Post(e.srv.URL+"/a/"+tok+"/shared", "application/json", strings.NewReader(`{"note":"ads too"}`))
	if res.StatusCode != 200 {
		t.Fatalf("shared: %d", res.StatusCode)
	}
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	fw, _ := mw.CreateFormFile("files", "content.csv")
	fw.Write([]byte(testIG))
	mw.Close()
	res, _ = http.Post(e.srv.URL+"/a/"+tok+"/upload", mw.FormDataContentType(), &buf)
	body, _ := io.ReadAll(res.Body)
	if res.StatusCode != 200 || !strings.Contains(string(body), "3 posts") {
		t.Fatalf("upload: %d %s", res.StatusCode, body)
	}

	_, out = e.do(t, "GET", "/api/audits/"+id, nil, true)
	if a := out["audit"].(map[string]any); a["status"] != "Data in" || !strings.Contains(a["notes"].(string), "ads too") || out["data"].(map[string]any)["posts"].(float64) != 3 {
		t.Fatalf("after upload: %v", out)
	}

	// Pulling from Meta without a token explains what's missing.
	resp, out = e.do(t, "POST", "/api/audits/"+id+"/pull", map[string]any{"ig": "1"}, true)
	if resp.StatusCode == 200 || !strings.Contains(out["error"].(string), "META_ACCESS_TOKEN") {
		t.Fatalf("pull without Meta: %d %v", resp.StatusCode, out)
	}

	// Work out the report and have Claude write it.
	resp, out = e.do(t, "POST", "/api/audits/"+id+"/analyze", map[string]any{"write": true}, true)
	if resp.StatusCode != 200 {
		t.Fatalf("analyze: %d %v", resp.StatusCode, out)
	}
	if !strings.Contains(prompt, "Instagram \\u0026 Meta Ads audit") && !strings.Contains(prompt, "Lead with the one change") {
		t.Fatal("the built-in audit playbook should reach Claude")
	}
	if !strings.Contains(prompt, "avgReach") {
		t.Fatal("the report should reach Claude")
	}
	a = out["audit"].(map[string]any)
	if a["status"] != "Ready" || a["headline"] != "Reels carry @tallyfield" || !strings.Contains(a["writeup"].(string), "## Recommendations") {
		t.Fatalf("audit after analyze: %v", a)
	}
	if p := pub(); !strings.Contains(p, "Reels carry @tallyfield") || !strings.Contains(p, "What to do next") || !strings.Contains(p, "Three reels a week") || !strings.Contains(p, "When to post") {
		t.Fatal("the client's page should now show the report")
	}

	resp, out = e.do(t, "POST", "/api/audits/"+id+"/deck", nil, true)
	if resp.StatusCode != 200 || !strings.HasPrefix(out["link"].(string), "https://drive/") {
		t.Fatalf("deck: %d %v", resp.StatusCode, out)
	}
	n := 0
	for _, name := range drive.names {
		if strings.HasPrefix(name, "Audit data") {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("one data snapshot expected in Drive, got %d (%v)", n, drive.names)
	}
}
