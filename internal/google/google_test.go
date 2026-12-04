package google

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// fakeGoogle answers the handful of Google endpoints Studio uses.
type fakeGoogle struct {
	*httptest.Server
	sent      string
	event     map[string]any
	folders   int
	uploaded  string
	sheetVals [][]any
	refreshes int
	revoked   bool
}

func newFake(t *testing.T) *fakeGoogle {
	f := &fakeGoogle{}
	idTok := "x." + base64.RawURLEncoding.EncodeToString([]byte(`{"email":"sagnik.aftermorphe@gmail.com"}`)) + ".y"
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/token" && r.URL.Path != "/revoke" && r.Header.Get("Authorization") != "Bearer acc" {
			w.WriteHeader(401)
			return
		}
		switch {
		case r.URL.Path == "/token":
			r.ParseForm()
			if r.Form.Get("grant_type") == "authorization_code" {
				if r.Form.Get("code") != "good" {
					w.WriteHeader(400)
					w.Write([]byte(`{"error":"invalid_grant"}`))
					return
				}
				w.Write([]byte(`{"access_token":"acc","expires_in":3600,"refresh_token":"ref","scope":"s","id_token":"` + idTok + `"}`))
				return
			}
			f.refreshes++
			w.Write([]byte(`{"access_token":"acc","expires_in":3600}`))
		case r.URL.Path == "/revoke":
			f.revoked = true
		case r.URL.Path == "/gmail/users/me/messages/send":
			var b struct{ Raw string }
			json.NewDecoder(r.Body).Decode(&b)
			raw, _ := base64.RawURLEncoding.DecodeString(b.Raw)
			f.sent = string(raw)
			w.Write([]byte(`{"id":"m1"}`))
		case r.URL.Path == "/cal/calendars/primary/events" && r.Method == "POST":
			json.NewDecoder(r.Body).Decode(&f.event)
			w.Write([]byte(`{"id":"e1","summary":"Discovery call","htmlLink":"https://cal/e1","hangoutLink":"https://meet.google.com/abc","start":{"dateTime":"2026-12-05T11:00:00+05:30"},"end":{"dateTime":"2026-12-05T11:30:00+05:30"}}`))
		case r.URL.Path == "/cal/calendars/primary/events":
			w.Write([]byte(`{"items":[{"id":"e1","summary":"Call","start":{"date":"2026-12-05"},"end":{"date":"2026-12-06"}}]}`))
		case r.URL.Path == "/drive/files" && r.Method == "GET":
			q := r.URL.Query().Get("q")
			if strings.Contains(q, "application/vnd.google-apps.folder") {
				if f.folders == 0 {
					w.Write([]byte(`{"files":[]}`))
				} else {
					w.Write([]byte(`{"files":[{"id":"fold"}]}`))
				}
				return
			}
			w.Write([]byte(`{"files":[{"id":"f1","name":"brief.pdf","webViewLink":"https://drive/f1"}]}`))
		case r.URL.Path == "/drive/files" && r.Method == "POST":
			var b map[string]any
			json.NewDecoder(r.Body).Decode(&b)
			if b["mimeType"] == "application/vnd.google-apps.folder" {
				f.folders++
				w.Write([]byte(`{"id":"fold"}`))
				return
			}
			w.Write([]byte(`{"id":"sh1","name":"Clients","webViewLink":"https://sheets/sh1"}`))
		case r.URL.Path == "/upload/files":
			b, _ := io.ReadAll(r.Body)
			f.uploaded = string(b)
			w.Write([]byte(`{"id":"f2","name":"logo.png","webViewLink":"https://drive/f2"}`))
		case strings.HasPrefix(r.URL.Path, "/sheets/spreadsheets/sh1/values/A1"):
			var b struct{ Values [][]any }
			json.NewDecoder(r.Body).Decode(&b)
			f.sheetVals = b.Values
			w.Write([]byte(`{}`))
		case r.URL.Path == "/drive/files/img1" && r.Method == "GET" && r.URL.Query().Get("alt") == "media":
			w.Header().Set("Content-Type", "image/png")
			w.Write([]byte("PNGDATA"))
		case strings.HasPrefix(r.URL.Path, "/drive/files/") && r.Method == "PATCH":
			w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func client(f *fakeGoogle) *Client {
	return &Client{ClientID: "id", ClientSecret: "sec", RedirectURL: "https://site/api/google/callback", Store: &MemStore{},
		AuthURL: f.URL + "/auth", TokenURL: f.URL + "/token", RevokeURL: f.URL + "/revoke", GmailURL: f.URL + "/gmail",
		CalendarURL: f.URL + "/cal", DriveURL: f.URL + "/drive", UploadURL: f.URL + "/upload", SheetsURL: f.URL + "/sheets"}
}

func TestConnectAndUse(t *testing.T) {
	ctx := context.Background()
	f := newFake(t)
	c := client(f)
	if !strings.Contains(c.AuthCodeURL("st"), "access_type=offline") || !strings.Contains(c.AuthCodeURL("st"), "gmail.send") {
		t.Fatal("auth URL must ask for offline access and the scopes")
	}
	if _, err := c.SendEmail(ctx, Email{To: []string{"a@b.co"}, Subject: "s", Body: "b"}); err != ErrNotConnected {
		t.Fatalf("want not connected, got %v", err)
	}
	if _, err := c.Exchange(ctx, "bad"); err == nil {
		t.Fatal("bad code must fail")
	}
	tok, err := c.Exchange(ctx, "good")
	if err != nil || tok.Email != "sagnik.aftermorphe@gmail.com" || tok.Refresh != "ref" {
		t.Fatalf("exchange: %+v %v", tok, err)
	}

	// Email: header injection is neutralised, non-ASCII subject encoded.
	if _, err := c.SendEmail(ctx, Email{To: []string{"riya@minted.in"}, Subject: "Invoice ₹40,000\r\nBcc: evil@x.com", Body: "Hi Riya,\nThanks!"}); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(f.sent, "\r\nBcc:") || !strings.Contains(f.sent, "=?UTF-8?B?") || !strings.Contains(f.sent, "From: sagnik.aftermorphe@gmail.com") {
		t.Fatalf("message: %q", f.sent)
	}
	if _, err := c.SendEmail(ctx, Email{To: []string{"not an email"}, Subject: "s", Body: "b"}); err == nil {
		t.Fatal("bad address must fail")
	}

	// Meeting with a Meet link.
	ev, err := c.CreateMeeting(ctx, Meeting{Title: "Discovery call", Start: time.Date(2026, 12, 5, 11, 0, 0, 0, time.FixedZone("IST", 19800)), Minutes: 30, TimeZone: "Asia/Kolkata", Attendees: []string{"riya@minted.in"}, Meet: true})
	if err != nil || ev.MeetLink != "https://meet.google.com/abc" {
		t.Fatalf("meeting: %+v %v", ev, err)
	}
	if f.event["conferenceData"] == nil || f.event["attendees"] == nil {
		t.Fatalf("event body: %v", f.event)
	}
	if list, err := c.Upcoming(ctx, 7); err != nil || len(list) != 1 || !list[0].AllDay {
		t.Fatalf("upcoming: %v %v", list, err)
	}

	// Drive: folder created once, then reused.
	if files, err := c.Files(ctx); err != nil || len(files) != 1 {
		t.Fatalf("files: %v %v", files, err)
	}
	if _, err := c.Upload(ctx, "logo.png", "image/png", strings.NewReader("PNGDATA")); err != nil || !strings.Contains(f.uploaded, `"parents":["fold"]`) || !strings.Contains(f.uploaded, "PNGDATA") {
		t.Fatalf("upload: %v %q", err, f.uploaded)
	}
	if f.folders != 1 {
		t.Fatalf("folder created %d times", f.folders)
	}
	if err := c.Trash(ctx, "f1"); err != nil {
		t.Fatal(err)
	}
	sh, err := c.ExportSheet(ctx, "Clients", [][]any{{"Name", "Retainer"}, {"Minted", 40000}})
	if err != nil || sh.Link != "https://sheets/sh1" || len(f.sheetVals) != 2 {
		t.Fatalf("sheet: %+v %v %v", sh, err, f.sheetVals)
	}

	if err := c.Disconnect(ctx); err != nil || !f.revoked {
		t.Fatalf("disconnect: %v", err)
	}
	if st, _ := c.Status(ctx); st.Refresh != "" {
		t.Fatal("token must be forgotten")
	}
}

func TestSecretStore(t *testing.T) {
	api := &fakeSecrets{}
	s := SecretStore{API: api, Name: "GOOGLE_TOKEN"}
	if tok, err := s.Load(context.Background()); err != nil || tok.Refresh != "" {
		t.Fatalf("empty: %v %v", tok, err)
	}
	s.Save(context.Background(), Token{Refresh: "r", Email: "a@b.co"})
	if tok, _ := s.Load(context.Background()); tok.Refresh != "r" {
		t.Fatal("round trip")
	}
	s.Save(context.Background(), Token{})
	if tok, _ := s.Load(context.Background()); tok.Refresh != "" || api.val != "none" {
		t.Fatal("disconnect stores none")
	}
}

type fakeSecrets struct{ val string }

func (f *fakeSecrets) Latest(context.Context, string) (string, error) {
	if f.val == "" {
		return "", &notFound{}
	}
	return f.val, nil
}
func (f *fakeSecrets) AddVersion(_ context.Context, _ string, v string) (string, error) {
	f.val = v
	return "v", nil
}
func (f *fakeSecrets) DestroyOthers(context.Context, string, string) error { return nil }

type notFound struct{}

func (*notFound) Error() string { return "secret manager 404 Not Found: Secret Version not found" }

func TestDownload(t *testing.T) {
	ctx := context.Background()
	f := newFake(t)
	c := client(f)
	if _, err := c.Exchange(ctx, "good"); err != nil {
		t.Fatal(err)
	}
	b, typ, err := c.Download(ctx, "img1")
	if err != nil || string(b) != "PNGDATA" || typ != "image/png" {
		t.Fatalf("download: %q %q %v", b, typ, err)
	}
	if _, _, err := c.Download(ctx, "missing"); err == nil || !strings.Contains(err.Error(), "Studio folder") {
		t.Fatalf("missing file: %v", err)
	}
}

// rewriter sends requests for Google's real hosts to the fake server and
// records the URLs the client built.
type rewriter struct {
	to   string
	seen []string
}

func (rw *rewriter) RoundTrip(r *http.Request) (*http.Response, error) {
	rw.seen = append(rw.seen, r.URL.Scheme+"://"+r.URL.Host+r.URL.Path)
	u := *r.URL
	path := r.URL.Path
	switch {
	case r.URL.Host == "oauth2.googleapis.com":
		// "/token" stays as it is
	case strings.HasPrefix(path, "/drive/v3"):
		path = "/drive" + strings.TrimPrefix(path, "/drive/v3")
	case strings.HasPrefix(path, "/upload/drive/v3"):
		path = "/upload" + strings.TrimPrefix(path, "/upload/drive/v3")
	}
	target := strings.TrimPrefix(rw.to, "http://")
	u.Scheme, u.Host, u.Path = "http", target, path
	r2 := r.Clone(r.Context())
	r2.URL = &u
	r2.Host = target
	return http.DefaultTransport.RoundTrip(r2)
}

// TestDefaultURLsOnFirstDriveCall is the regression test for "unsupported
// protocol scheme": a fresh client (no URLs set, as in production) whose
// first call is a Drive listing must use Google's real Drive address.
func TestDefaultURLsOnFirstDriveCall(t *testing.T) {
	f := newFake(t)
	rw := &rewriter{to: f.URL}
	store := &MemStore{}
	store.Save(context.Background(), Token{Refresh: "ref"})
	c := &Client{ClientID: "id", ClientSecret: "sec", Store: store, HTTP: &http.Client{Transport: rw}}
	f.folders = 1
	files, err := c.Files(context.Background())
	if err != nil {
		t.Fatalf("files: %v (requests: %v)", err, rw.seen)
	}
	if len(files) != 1 {
		t.Fatalf("files: %+v", files)
	}
	found := false
	for _, u := range rw.seen {
		if u == "https://www.googleapis.com/drive/v3/files" {
			found = true
		}
	}
	if !found {
		t.Fatalf("Drive wasn't called at its real address: %v", rw.seen)
	}
}
