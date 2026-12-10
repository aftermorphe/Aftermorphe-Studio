package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
)

type env struct {
	srv   *httptest.Server
	c     *http.Client
	store *leads.Store
	mail  *fakeMail
}

func newJar() http.CookieJar { j, _ := cookiejar.New(nil); return j }

func mailOf(t *testing.T, e env) *fakeMail { t.Helper(); return e.mail }

func setup(t *testing.T) env { t.Helper(); return setupWith(t, nil) }

func setupWith(t *testing.T, opt func(*Deps)) env {
	t.Helper()
	pw, err := auth.NewStaticStore("a long test password")
	if err != nil {
		t.Fatal(err)
	}
	fm := &fakeMail{}
	store := leads.NewStore(leads.NewMemRepo(), nil)
	store.Sync(context.Background(), true)
	page := strings.Repeat("<p>Aftermorphe</p>", 200)
	d := Deps{
		Store: store, Coll: coll.NewStore(coll.NewMemBackend(), nil), Google: &google.Client{Store: &google.MemStore{}}, Sessions: auth.Sessions{Secret: []byte(strings.Repeat("s", 32))},
		AdminEmail: "me@aftermorphe.com", Passwords: pw, Mailer: fm, PublicURL: "https://aftermorphe.test",
		Site:   fstest.MapFS{"index.html": {Data: []byte("<!DOCTYPE html>" + page)}, "privacy.html": {Data: []byte("privacy")}, "invoice.html": {Data: []byte("<!DOCTYPE html>invoice")}},
		Studio: fstest.MapFS{"index.html": {Data: []byte("studio")}, "login.html": {Data: []byte("login")}, "forgot.html": {Data: []byte("forgot")}, "reset.html": {Data: []byte("reset")}, "app.js": {Data: []byte("js")}},
		Ledger: &ledger.Memory{Keep: true},
	}
	if opt != nil {
		opt(&d)
	}
	h, err := New(d)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	jar, _ := cookiejar.New(nil)
	return env{srv, &http.Client{Jar: jar, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, store, fm}
}

func (e env) do(t *testing.T, method, path string, body any, studio bool) (*http.Response, map[string]any) {
	t.Helper()
	var r io.Reader
	if body != nil {
		b, _ := json.Marshal(body)
		r = bytes.NewReader(b)
	}
	req, _ := http.NewRequest(method, e.srv.URL+path, r)
	req.Header.Set("Content-Type", "application/json")
	if studio {
		req.Header.Set("X-Studio", "1")
	}
	resp, err := e.c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	out := map[string]any{}
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp, out
}

func (e env) login(t *testing.T) {
	if resp, _ := e.do(t, "POST", "/api/login", map[string]string{"email": "Me@Aftermorphe.com", "password": "a long test password"}, false); resp.StatusCode != 200 {
		t.Fatalf("login status %d", resp.StatusCode)
	}
}

func TestAuthRequired(t *testing.T) {
	e := setup(t)
	if resp, _ := e.do(t, "GET", "/api/leads", nil, true); resp.StatusCode != 401 {
		t.Fatalf("want 401, got %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/api/login", map[string]string{"email": "me@aftermorphe.com", "password": "wrong password!!"}, false); resp.StatusCode != 401 {
		t.Fatal("wrong password accepted")
	}
	resp, _ := e.do(t, "GET", "/studio/", nil, false)
	if resp.StatusCode != http.StatusSeeOther || resp.Header.Get("Location") != "/studio/login" {
		t.Fatalf("studio should redirect to login, got %d %s", resp.StatusCode, resp.Header.Get("Location"))
	}
	e.login(t)
	if resp, _ := e.do(t, "POST", "/api/leads", map[string]string{"name": "X"}, false); resp.StatusCode != 403 {
		t.Fatal("writes without X-Studio header must be refused (CSRF)")
	}
	if resp, _ := e.do(t, "GET", "/studio/", nil, false); resp.StatusCode != 200 {
		t.Fatal("signed-in user should see Studio")
	}
}

func TestLeadLifecycle(t *testing.T) {
	e := setup(t)
	e.login(t)
	resp, l := e.do(t, "POST", "/api/leads", map[string]any{"name": "Priya Nair", "email": "priya@nair.in", "budget": 60000, "status": "Negotiation"}, true)
	if resp.StatusCode != 201 {
		t.Fatalf("create %d %v", resp.StatusCode, l)
	}
	id := l["id"].(string)
	if resp, d := e.do(t, "POST", "/api/leads", map[string]any{"name": "Dup", "email": "PRIYA@nair.in"}, true); resp.StatusCode != 409 || d["duplicate"] == nil {
		t.Fatalf("duplicate should 409, got %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "POST", "/api/leads?force=1", map[string]any{"name": "Dup", "email": "priya@nair.in"}, true); resp.StatusCode != 201 {
		t.Fatal("force should allow duplicates")
	}
	if resp, d := e.do(t, "PATCH", "/api/leads/"+id+"/stage", map[string]string{"stage": "Won"}, true); resp.StatusCode != 200 || d["status"] != "Won" || d["wonAt"] == "0001-01-01T00:00:00Z" {
		t.Fatalf("move %d %v", resp.StatusCode, d)
	}
	if resp, _ := e.do(t, "POST", "/api/leads/"+id+"/activities", map[string]string{"type": "Call", "text": "Kick-off booked"}, true); resp.StatusCode != 201 {
		t.Fatal("add activity")
	}
	_, acts := e.do(t, "GET", "/api/leads/"+id+"/activities", nil, true)
	if n := len(acts["activities"].([]any)); n != 3 { // created, stage, call
		t.Fatalf("activities = %d", n)
	}
	_, list := e.do(t, "GET", "/api/leads", nil, true)
	if n := len(list["leads"].([]any)); n != 2 {
		t.Fatalf("leads = %d", n)
	}
	if resp, _ := e.do(t, "PUT", "/api/leads/"+id, map[string]any{"name": ""}, true); resp.StatusCode != 400 {
		t.Fatal("empty name should be 400")
	}
	if resp, _ := e.do(t, "DELETE", "/api/leads/"+id, nil, true); resp.StatusCode != 200 {
		t.Fatal("delete")
	}
	if resp, _ := e.do(t, "PUT", "/api/leads/"+id, map[string]any{"name": "Gone"}, true); resp.StatusCode != 404 {
		t.Fatal("deleted lead should 404")
	}
}

func TestImport(t *testing.T) {
	e := setup(t)
	e.login(t)
	_, _ = e.do(t, "POST", "/api/leads", map[string]any{"name": "Existing", "email": "x@y.in"}, true)
	_, r := e.do(t, "POST", "/api/leads/import", map[string]any{"source": "Meta lead ad", "rows": []map[string]any{
		{"name": "Ravi", "email": "ravi@kumar.in"}, {"email": "x@y.in"}, {"name": ""}, {"phone": "9811122233"},
	}}, true)
	if r["added"].(float64) != 2 || r["skipped"].(float64) != 2 {
		t.Fatalf("import result %v", r)
	}
}

func TestPublicLeadForm(t *testing.T) {
	e := setup(t)
	if resp, _ := e.do(t, "POST", "/api/public/lead", map[string]string{"name": "Bot", "email": "b@o.t", "website_url": "spam"}, false); resp.StatusCode != 200 {
		t.Fatal("honeypot should look like success")
	}
	if resp, _ := e.do(t, "POST", "/api/public/lead", map[string]string{"name": "Fast", "email": "f@a.st", "elapsed_ms": "300"}, false); resp.StatusCode != 200 {
		t.Fatal("too-fast submit should look like success")
	}
	if resp, _ := e.do(t, "POST", "/api/public/lead", map[string]string{"name": "No contact"}, false); resp.StatusCode != 400 {
		t.Fatal("needs email or phone")
	}
	resp, _ := e.do(t, "POST", "/api/public/lead", map[string]string{"name": "Kabir Sen", "email": "kabir@senbakes.in", "city": "Kolkata", "budget": "₹25k–75k / $300–900", "start": "ASAP", "need": "AI Ads", "elapsed_ms": "9000", "consent": "true"}, false)
	if resp.StatusCode != 200 {
		t.Fatalf("public lead %d", resp.StatusCode)
	}
	list, _ := e.store.List()
	if len(list) != 1 || list[0].Source != "Website form" || list[0].Timeline != "ASAP" || !list[0].Consent || !strings.Contains(list[0].Notes, "AI Ads") {
		t.Fatalf("unexpected leads: %+v", list)
	}
	req, _ := http.NewRequest("POST", e.srv.URL+"/api/public/lead", strings.NewReader(`{"name":"x","email":"x@x.in"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Origin", "https://evil.example")
	r2, _ := http.DefaultClient.Do(req)
	if r2.StatusCode != 403 {
		t.Fatalf("foreign origin should be refused, got %d", r2.StatusCode)
	}
}

func TestStaticGzipETagAndHeaders(t *testing.T) {
	e := setup(t)
	req, _ := http.NewRequest("GET", e.srv.URL+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	resp, err := (&http.Transport{DisableCompression: true}).RoundTrip(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.Header.Get("Content-Encoding") != "gzip" || resp.Header.Get("ETag") == "" || resp.Header.Get("Content-Security-Policy") == "" {
		t.Fatalf("headers: %v", resp.Header)
	}
	req2, _ := http.NewRequest("GET", e.srv.URL+"/", nil)
	req2.Header.Set("If-None-Match", resp.Header.Get("ETag"))
	r2, _ := http.DefaultClient.Do(req2)
	if r2.StatusCode != 304 {
		t.Fatalf("want 304, got %d", r2.StatusCode)
	}
	if resp, d := e.do(t, "GET", "/healthz", nil, false); resp.StatusCode != 200 || d["notionReady"] != true {
		t.Fatal("health")
	}
}

func TestCleanURLs(t *testing.T) {
	e := setup(t)
	for path, want := range map[string]int{"/privacy": 200, "/privacy.html": 200, "/nope": 404} {
		resp, err := e.c.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != want {
			t.Errorf("%s: got %d, want %d", path, resp.StatusCode, want)
		}
	}
}
