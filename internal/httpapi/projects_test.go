package httpapi

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
	"github.com/aftermorphe/aftermorphe-studio/internal/integrations"
)

// memDrive is an in-memory Drive: folders, files, moves and the token endpoint.
type memDrive struct {
	*httptest.Server
	mu       sync.Mutex
	n        int
	items    map[string]*driveItem
	sessions map[string]*upSession // resumable uploads in progress
}

type upSession struct {
	Name, Mime string
	Parents    []string
	Size       int64
	Data       []byte
}

type driveItem struct {
	ID, Name, Mime string
	Parents        []string
	Data           []byte
}

var (
	qName    = regexp.MustCompile(`name = '((?:[^'\\]|\\.)*)'`)
	qParents = regexp.MustCompile(`'([^']+)' in parents`)
)

func newMemDrive(t *testing.T) *memDrive {
	f := &memDrive{items: map[string]*driveItem{}, sessions: map[string]*upSession{}}
	f.Server = httptest.NewServer(http.HandlerFunc(f.serve))
	t.Cleanup(f.Close)
	return f
}

func (f *memDrive) add(name, mimeType string, parents []string, data []byte) *driveItem {
	f.n++
	it := &driveItem{ID: fmt.Sprintf("1drv%024d", f.n), Name: name, Mime: mimeType, Parents: parents, Data: data}
	f.items[it.ID] = it
	return it
}

func (it *driveItem) json() map[string]any {
	return map[string]any{"id": it.ID, "name": it.Name, "mimeType": it.Mime, "parents": it.Parents, "webViewLink": "https://drive.test/" + it.ID, "modifiedTime": time.Now().UTC().Format(time.RFC3339)}
}

func (f *memDrive) serve(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case r.URL.Path == "/token":
		w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
	case r.Method == http.MethodGet && r.URL.Path == "/drive/files":
		q := r.URL.Query().Get("q")
		var name string
		if m := qName.FindStringSubmatch(q); m != nil {
			name = strings.NewReplacer(`\'`, `'`, `\\`, `\`).Replace(m[1])
		}
		parents := map[string]bool{}
		for _, m := range qParents.FindAllStringSubmatch(q, -1) {
			parents[m[1]] = true
		}
		wantFolders := strings.Contains(q, "mimeType = '"+google.FolderMime+"'")
		anyKind := !strings.Contains(q, "mimeType")
		var out []map[string]any
		for _, it := range f.items {
			isFolder := it.Mime == google.FolderMime
			if (!anyKind && wantFolders != isFolder) || (name != "" && it.Name != name) {
				continue
			}
			if len(parents) > 0 {
				ok := false
				for _, p := range it.Parents {
					ok = ok || parents[p]
				}
				if !ok {
					continue
				}
			}
			out = append(out, it.json())
		}
		json.NewEncoder(w).Encode(map[string]any{"files": out})
	case r.Method == http.MethodPost && r.URL.Path == "/drive/files":
		var b struct {
			Name, MimeType string
			Parents        []string
		}
		json.NewDecoder(r.Body).Decode(&b)
		if len(b.Parents) == 0 {
			b.Parents = []string{"root"}
		}
		json.NewEncoder(w).Encode(f.add(b.Name, b.MimeType, b.Parents, nil).json())
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/drive/files/") && r.URL.Query().Get("alt") == "media":
		it := f.items[strings.TrimPrefix(r.URL.Path, "/drive/files/")]
		if it == nil {
			http.Error(w, "not found", 404)
			return
		}
		w.Header().Set("Content-Type", it.Mime)
		http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(it.Data)) // honours Range, like Drive
	case r.Method == http.MethodGet && strings.HasPrefix(r.URL.Path, "/drive/files/"):
		it := f.items[strings.TrimPrefix(r.URL.Path, "/drive/files/")]
		if it == nil {
			http.Error(w, `{"error":{"message":"not found"}}`, 404)
			return
		}
		json.NewEncoder(w).Encode(it.json())
	case r.Method == http.MethodPatch && strings.HasPrefix(r.URL.Path, "/drive/files/"):
		it := f.items[strings.TrimPrefix(r.URL.Path, "/drive/files/")]
		if it == nil {
			http.Error(w, `{"error":{"message":"not found"}}`, 404)
			return
		}
		var body struct {
			Trashed bool   `json:"trashed"`
			Name    string `json:"name"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Name != "" {
			it.Name = body.Name
		}
		if body.Trashed {
			delete(f.items, it.ID)
			json.NewEncoder(w).Encode(it.json())
			return
		}
		add, rm := r.URL.Query().Get("addParents"), r.URL.Query().Get("removeParents")
		var ps []string
		for _, p := range it.Parents {
			if p != rm {
				ps = append(ps, p)
			}
		}
		it.Parents = append(ps, add)
		json.NewEncoder(w).Encode(it.json())
	case r.Method == http.MethodPost && r.URL.Path == "/upload/files" && r.URL.Query().Get("uploadType") == "resumable":
		var meta struct {
			Name    string
			Parents []string
		}
		json.NewDecoder(r.Body).Decode(&meta)
		size, _ := strconv.ParseInt(r.Header.Get("X-Upload-Content-Length"), 10, 64)
		id := fmt.Sprintf("up%d", len(f.sessions)+1)
		f.sessions[id] = &upSession{Name: meta.Name, Mime: r.Header.Get("X-Upload-Content-Type"), Parents: meta.Parents, Size: size}
		w.Header().Set("Location", f.URL+"/upload/files?uploadType=resumable&upload_id="+id)
	case r.Method == http.MethodPut && r.URL.Path == "/upload/files":
		ss := f.sessions[r.URL.Query().Get("upload_id")]
		if ss == nil {
			http.Error(w, `{"error":{"message":"no session"}}`, 404)
			return
		}
		data, _ := io.ReadAll(r.Body)
		cr := r.Header.Get("Content-Range")
		if !strings.HasPrefix(cr, "bytes */") {
			var a, b, total int64
			if _, err := fmt.Sscanf(cr, "bytes %d-%d/%d", &a, &b, &total); err != nil || a != int64(len(ss.Data)) || b-a+1 != int64(len(data)) {
				http.Error(w, `{"error":{"message":"bad range"}}`, 400)
				return
			}
			ss.Data = append(ss.Data, data...)
		}
		if int64(len(ss.Data)) == ss.Size {
			json.NewEncoder(w).Encode(f.add(ss.Name, ss.Mime, ss.Parents, ss.Data).json())
			delete(f.sessions, r.URL.Query().Get("upload_id"))
			return
		}
		if len(ss.Data) > 0 {
			w.Header().Set("Range", fmt.Sprintf("bytes=0-%d", len(ss.Data)-1))
		}
		w.WriteHeader(http.StatusPermanentRedirect)
	case r.Method == http.MethodPost && r.URL.Path == "/upload/files":
		_, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		mr := multipart.NewReader(r.Body, params["boundary"])
		p, _ := mr.NextPart()
		var meta struct {
			Name    string
			Parents []string
		}
		json.NewDecoder(p).Decode(&meta)
		p, _ = mr.NextPart()
		data, _ := io.ReadAll(p)
		json.NewEncoder(w).Encode(f.add(meta.Name, p.Header.Get("Content-Type"), meta.Parents, data).json())
	default:
		http.Error(w, "unexpected "+r.Method+" "+r.URL.Path, 500)
	}
}

// path returns the folder path of an item, e.g. "Aftermorphe Studio/Clients/Acme/02 Images".
func (f *memDrive) path(id string) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var parts []string
	for it := f.items[id]; it != nil; it = f.items[it.Parents[0]] {
		parts = append([]string{it.Name}, parts...)
	}
	return strings.Join(parts, "/")
}

func (f *memDrive) find(name string) *driveItem {
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, it := range f.items {
		if it.Name == name {
			return it
		}
	}
	return nil
}

func driveEnv(t *testing.T, opt func(*Deps)) (env, *memDrive) {
	fd := newMemDrive(t)
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "c", ClientSecret: "s", Store: &google.MemStore{}, TokenURL: fd.URL + "/token", DriveURL: fd.URL + "/drive", UploadURL: fd.URL + "/upload"}
		d.Google.Store.Save(t.Context(), google.Token{Refresh: "r", Email: "studio@aftermorphe.test"})
		if opt != nil {
			opt(d)
		}
	})
	e.login(t)
	return e, fd
}

func (e env) upload(t *testing.T, path, name, ctype string, data []byte) (*http.Response, []map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	mw := multipart.NewWriter(&buf)
	h := make(map[string][]string)
	h["Content-Disposition"] = []string{fmt.Sprintf(`form-data; name="file"; filename=%q`, name)}
	h["Content-Type"] = []string{ctype}
	pw, _ := mw.CreatePart(h)
	pw.Write(data)
	mw.Close()
	req, _ := http.NewRequest("POST", e.srv.URL+path, &buf)
	req.Header.Set("Content-Type", mw.FormDataContentType())
	req.Header.Set("X-Studio", "1")
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out []map[string]any
	json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func TestClientProjectFolders(t *testing.T) {
	f := newFakeImages(t)
	e, fd := driveEnv(t, func(d *Deps) { d.Images = &imagegen.Client{Key: "sk-test", Base: f.URL} })

	// Before onboarding: work for "Acme Foods" goes to Prospects, own work to Aftermorphe.
	if resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"client": "Acme Foods", "brief": "a jar", "model": "flare", "quality": "low", "n": 1}, true); resp.StatusCode != 200 {
		t.Fatalf("generate: %d %v", resp.StatusCode, out)
	}
	if resp, out := e.do(t, "POST", "/api/images/generate", map[string]any{"brief": "our logo", "model": "flare", "quality": "low", "n": 1}, true); resp.StatusCode != 200 {
		t.Fatalf("generate own: %d %v", resp.StatusCode, out)
	}
	var acmeImg, ownImg string
	for id, it := range fd.items {
		if it.Mime == google.FolderMime {
			continue
		}
		if strings.Contains(it.Name, "Acme Foods") {
			acmeImg = id
		} else if strings.HasPrefix(it.Name, "Aftermorphe –") {
			ownImg = id
		}
	}
	if got := fd.path(acmeImg); got != "Aftermorphe Studio/Prospects/Acme Foods/02 Images/"+fd.items[acmeImg].Name {
		t.Fatalf("prospect image path: %q", got)
	}
	if got := fd.path(ownImg); !strings.HasPrefix(got, "Aftermorphe Studio/Aftermorphe/02 Images/") {
		t.Fatalf("own image path: %q", got)
	}

	// Onboarding: adding the client sets up their folders and moves the prospect folder.
	resp, c := e.do(t, "POST", "/api/c/clients", map[string]any{"name": "Acme Foods", "status": "Active"}, true)
	if resp.StatusCode != 201 {
		t.Fatalf("create client: %d %v", resp.StatusCode, c)
	}
	id := c["_id"].(string)
	var p map[string]any
	for i := 0; i < 50; i++ { // set up runs in the background
		_, p = e.do(t, "GET", "/api/clients/"+id+"/project", nil, true)
		if p["setUp"] == true {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if p["setUp"] != true || p["area"] != "Clients" {
		t.Fatalf("project after onboarding: %v", p)
	}
	if got := fd.path(acmeImg); got != "Aftermorphe Studio/Clients/Acme Foods/02 Images/"+fd.items[acmeImg].Name {
		t.Fatalf("image should move with the folder: %q", got)
	}
	folders := p["folders"].([]any)
	if len(folders) != len(ProjectFolders) {
		t.Fatalf("folders: %v", folders)
	}
	imgs := folders[1].(map[string]any)
	if imgs["key"] != "images" || len(imgs["files"].([]any)) != 1 {
		t.Fatalf("images folder: %v", imgs)
	}
	if len(p["gens"].([]any)) != 1 {
		t.Fatalf("gens for client: %v", p["gens"])
	}

	// Brand asset upload lands in 01 Brand assets; a video in 03 Videos.
	resp, up := e.upload(t, "/api/clients/"+id+"/files?folder=brand", "logo.png", "image/png", testPNG)
	if resp.StatusCode != 201 || fd.path(up[0]["id"].(string)) != "Aftermorphe Studio/Clients/Acme Foods/01 Brand assets/logo.png" {
		t.Fatalf("brand upload: %d %v %s", resp.StatusCode, up, fd.path(up[0]["id"].(string)))
	}
	resp, up = e.upload(t, "/api/clients/"+id+"/files", "ad.mp4", "video/mp4", []byte("mp4"))
	if resp.StatusCode != 201 || !strings.HasPrefix(fd.path(up[0]["id"].(string)), "Aftermorphe Studio/Clients/Acme Foods/03 Videos/") {
		t.Fatalf("video upload: %v", fd.path(up[0]["id"].(string)))
	}
	if resp, _ := e.upload(t, "/api/clients/"+id+"/files?folder=nope", "x.png", "image/png", testPNG); resp.StatusCode != 400 {
		t.Fatalf("bad folder: %d", resp.StatusCode)
	}

	// Thumbnails serve listed project files only.
	logo := fd.find("logo.png")
	if resp, _ := e.do(t, "GET", "/api/images/thumb/"+logo.ID, nil, true); resp.StatusCode != 200 {
		t.Fatalf("thumb of a project file: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/api/images/thumb/id99999999", nil, true); resp.StatusCode != 404 {
		t.Fatalf("thumb of an unknown file: %d", resp.StatusCode)
	}

	// Setting up again changes nothing and keeps one folder per client.
	if resp, _ := e.do(t, "POST", "/api/clients/"+id+"/setup", nil, true); resp.StatusCode != 200 {
		t.Fatal("setup again")
	}
	n := 0
	for _, it := range fd.items {
		if it.Name == "Acme Foods" {
			n++
		}
	}
	if n != 1 {
		t.Fatalf("%d Acme Foods folders", n)
	}
}

func TestProjectWithoutGoogle(t *testing.T) {
	e := setup(t)
	e.login(t)
	_, c := e.do(t, "POST", "/api/c/clients", map[string]any{"name": "Solo"}, true)
	_, p := e.do(t, "GET", "/api/clients/"+c["_id"].(string)+"/project", nil, true)
	if p["google"] != false || p["setUp"] != false {
		t.Fatalf("project: %v", p)
	}
	if resp, _ := e.do(t, "POST", "/api/clients/"+c["_id"].(string)+"/setup", nil, true); resp.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("setup without Google: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "GET", "/api/clients/nope/project", nil, true); resp.StatusCode != 404 {
		t.Fatalf("unknown client: %d", resp.StatusCode)
	}
}

func TestIntegrationsAPI(t *testing.T) {
	f := newFakeImages(t)
	keys := &integrations.Store{Getenv: func(string) string { return "" }}
	e := setupWith(t, func(d *Deps) {
		d.Keys = keys
		d.Images = &imagegen.Client{KeyFunc: keys.Getter("openai", "key"), Base: f.URL}
	})
	e.login(t)
	_, u := e.do(t, "GET", "/api/images/usage", nil, true)
	if u["enabled"] != false {
		t.Fatalf("images on without a key: %v", u)
	}
	resp, out := e.do(t, "PUT", "/api/integrations/openai", map[string]string{"key": "sk-pasted-in-studio-1234"}, true)
	if resp.StatusCode != 200 || out["persistent"] != false {
		t.Fatalf("set: %d %v", resp.StatusCode, out)
	}
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "pasted-in-studio") || !strings.Contains(string(raw), "••••1234") {
		t.Fatalf("key leaked or not masked: %s", raw)
	}
	_, u = e.do(t, "GET", "/api/images/usage", nil, true)
	if u["enabled"] != true {
		t.Fatalf("images should be on with the pasted key: %v", u)
	}
	if resp, _ := e.do(t, "PUT", "/api/integrations/nope", map[string]string{"key": "x"}, true); resp.StatusCode != 400 {
		t.Fatalf("unknown provider: %d", resp.StatusCode)
	}
	if resp, out := e.do(t, "POST", "/api/integrations/suno/test", nil, true); resp.StatusCode != 200 || out["ok"] != false {
		t.Fatalf("suno test: %v", out)
	}
	if resp, _ := e.do(t, "DELETE", "/api/integrations/openai", nil, true); resp.StatusCode != 200 {
		t.Fatal("clear")
	}
	_, u = e.do(t, "GET", "/api/images/usage", nil, true)
	if u["enabled"] != false {
		t.Fatalf("images still on after removing the key: %v", u)
	}
	// Needs a signed-in session.
	e2 := setup(t)
	if resp, _ := e2.do(t, "GET", "/api/integrations", nil, true); resp.StatusCode != 401 {
		t.Fatalf("anonymous: %d", resp.StatusCode)
	}
}
