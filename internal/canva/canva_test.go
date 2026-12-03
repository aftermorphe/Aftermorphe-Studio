package canva

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

type fakeCanva struct {
	t          *testing.T
	challenge  string
	refreshes  int32
	importPoll int32
	lastMeta   string
	lastBody   []byte
}

func (f *fakeCanva) handler(w http.ResponseWriter, r *http.Request) {
	switch {
	case r.URL.Path == "/oauth/token":
		id, sec, _ := r.BasicAuth()
		if id != "cid" || sec != "csec" {
			w.WriteHeader(401)
			return
		}
		r.ParseForm()
		switch r.Form.Get("grant_type") {
		case "authorization_code":
			sum := sha256.Sum256([]byte(r.Form.Get("code_verifier")))
			if base64.RawURLEncoding.EncodeToString(sum[:]) != f.challenge || r.Form.Get("code") != "good" {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			w.Write([]byte(`{"access_token":"a1","refresh_token":"r1","expires_in":14400}`))
		case "refresh_token":
			n := atomic.AddInt32(&f.refreshes, 1)
			want := "r" + string(rune('0'+n))
			if r.Form.Get("refresh_token") != want {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":"invalid_grant"}`))
				return
			}
			w.Write([]byte(`{"access_token":"a` + string(rune('1'+n)) + `","refresh_token":"r` + string(rune('1'+n)) + `","expires_in":14400}`))
		}
	case r.URL.Path == "/users/me/profile":
		w.Write([]byte(`{"profile":{"display_name":"Sagnik"}}`))
	case r.URL.Path == "/imports" && r.Method == "POST":
		f.lastMeta = r.Header.Get("Import-Metadata")
		f.lastBody, _ = io.ReadAll(r.Body)
		w.Write([]byte(`{"job":{"id":"imp1","status":"in_progress"}}`))
	case r.URL.Path == "/imports/imp1":
		if atomic.AddInt32(&f.importPoll, 1) < 2 {
			w.Write([]byte(`{"job":{"id":"imp1","status":"in_progress"}}`))
			return
		}
		w.Write([]byte(`{"job":{"id":"imp1","status":"success","result":{"designs":[{"id":"DAF123","title":"Deck","page_count":5,"urls":{"edit_url":"https://www.canva.com/design/DAF123/edit","view_url":"https://www.canva.com/design/DAF123/view"}}]}}}`))
	case r.URL.Path == "/exports" && r.Method == "POST":
		var b map[string]any
		json.NewDecoder(r.Body).Decode(&b)
		if b["design_id"] != "DAF123" {
			w.WriteHeader(404)
			w.Write([]byte(`{"code":"not_found","message":"Design not found"}`))
			return
		}
		w.Write([]byte(`{"job":{"id":"ex1","status":"success","urls":["https://export.example/file.pdf"]}}`))
	default:
		w.WriteHeader(404)
		w.Write([]byte(`{"code":"not_found","message":"nope"}`))
	}
}

func setup(t *testing.T) (*Client, *fakeCanva, *MemStore) {
	f := &fakeCanva{t: t}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	st := &MemStore{}
	return &Client{ClientID: "cid", ClientSecret: "csec", RedirectURL: "https://studio.test/api/canva/callback", Store: st, APIURL: srv.URL, AuthURL: "https://canva.test/auth"}, f, st
}

func TestConnectRefreshImportExport(t *testing.T) {
	c, f, st := setup(t)
	ctx := context.Background()
	v, ch := NewPKCE()
	f.challenge = ch
	u, _ := url.Parse(c.AuthCodeURL("st8", ch))
	q := u.Query()
	if q.Get("code_challenge") != ch || q.Get("code_challenge_method") != "s256" || q.Get("state") != "st8" || !strings.Contains(q.Get("scope"), "design:content:write") {
		t.Fatalf("auth url %s", u)
	}
	if _, err := c.Exchange(ctx, "bad", v); err == nil {
		t.Fatal("bad code accepted")
	}
	tok, err := c.Exchange(ctx, "good", v)
	if err != nil || tok.Refresh != "r1" || tok.Name != "Sagnik" {
		t.Fatalf("%+v %v", tok, err)
	}

	// Expire the access token: the next call must refresh and store the rotated refresh token.
	st.t.Expiry = time.Now().Add(-time.Minute)
	c.loaded = time.Time{}
	job, err := c.Import(ctx, "A very long deck title that goes on well past fifty characters", "application/vnd.openxmlformats-officedocument.presentationml.presentation", []byte("PK..."))
	if err != nil || job.ID != "imp1" {
		t.Fatalf("%+v %v", job, err)
	}
	if st.t.Refresh != "r2" || st.t.Access != "a2" {
		t.Fatalf("rotated token not saved: %+v", st.t)
	}
	var meta struct {
		TitleBase64 string `json:"title_base64"`
	}
	json.Unmarshal([]byte(f.lastMeta), &meta)
	title, _ := base64.StdEncoding.DecodeString(meta.TitleBase64)
	if len([]rune(string(title))) != 50 || string(f.lastBody) != "PK..." {
		t.Fatalf("title %q body %q", title, f.lastBody)
	}
	job, err = Wait(ctx, job, 10*time.Second, c.ImportJob)
	if err != nil || job.Status != "success" || job.Result.Designs[0].ID != "DAF123" {
		t.Fatalf("%+v %v", job, err)
	}
	ex, err := c.Export(ctx, "DAF123", "pdf")
	if err != nil || len(ex.URLs) != 1 {
		t.Fatalf("%+v %v", ex, err)
	}
	if _, err := c.Export(ctx, "nope", "pdf"); err == nil || !strings.Contains(err.Error(), "Design not found") {
		t.Fatalf("expected API error, got %v", err)
	}
	if _, err := c.Export(ctx, "DAF123", "gif"); err == nil {
		t.Fatal("gif accepted")
	}
}

func TestRefreshRaceReloads(t *testing.T) {
	c, f, st := setup(t)
	ctx := context.Background()
	f.refreshes = 1 // the server already rotated r1 → r2 for "another instance"
	st.t = Token{Refresh: "r2", Access: "a2", Expiry: time.Now().Add(time.Hour)}
	c.tok, c.loaded = Token{Refresh: "r1"}, time.Now() // this instance still holds the used token
	if _, err := c.access(ctx); err != nil {
		t.Fatalf("expected reload to recover: %v", err)
	}
}

func TestNotConnected(t *testing.T) {
	c, _, _ := setup(t)
	if _, err := c.Import(context.Background(), "x", "", nil); err != ErrNotConnected {
		t.Fatalf("got %v", err)
	}
}
