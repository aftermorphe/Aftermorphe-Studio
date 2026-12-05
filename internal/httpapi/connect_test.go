package httpapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
)

// fakeMetaConnect plays Meta for the easy-connect flow: a public profile
// through Business Discovery, an ad account request the client approves, an
// Instagram account shared as a partner, assignment to the system user, and
// the data pull once the accounts are readable.
type fakeMetaConnect struct {
	*httptest.Server
	mu                               sync.Mutex
	requested, approved, igShared    bool
	assigned                         map[string]string // asset -> "user|tasks|business"
	requestForm                      string
	viewCountRefused, discoveryCalls int
	denyAssign                       bool // system user has the Employee role
	assignCalls                      int
}

func newFakeMetaConnect(t *testing.T) *fakeMetaConnect {
	f := &fakeMetaConnect{assigned: map[string]string{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		p := strings.TrimPrefix(r.URL.Path, "/v25.0/")
		r.ParseForm()
		q := r.Form
		j := func(v any) { json.NewEncoder(w).Encode(v) }
		deny := func() { w.WriteHeader(400); w.Write([]byte(`{"error":{"message":"no permission","code":10}}`)) }
		now := time.Now().UTC()
		switch {
		case p == "our" && strings.Contains(q.Get("fields"), "business_discovery"):
			f.discoveryCalls++
			if strings.Contains(q.Get("fields"), "view_count") {
				f.viewCountRefused++
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"message":"(#100) Tried accessing nonexisting field (view_count)","code":100}}`))
				return
			}
			j(map[string]any{"business_discovery": map[string]any{"id": "ig1", "username": "tallyfield", "followers_count": 537, "media_count": 30,
				"media": map[string]any{"data": []any{
					map[string]any{"id": "m1", "caption": "A ₹37,500 watch that collectors keep recommending", "like_count": 120, "comments_count": 9, "media_type": "VIDEO", "media_product_type": "REELS", "timestamp": now.Add(-48 * time.Hour).Format("2006-01-02T15:04:05-0700"), "permalink": "https://www.instagram.com/reel/AAA/", "thumbnail_url": "https://cdn/m1.jpg"},
					map[string]any{"id": "m2", "caption": "₹1 coin", "like_count": 40, "comments_count": 2, "media_type": "CAROUSEL_ALBUM", "timestamp": now.Add(-96 * time.Hour).Format("2006-01-02T15:04:05-0700"), "permalink": "https://www.instagram.com/p/BBB/", "media_url": "https://cdn/m2.jpg"},
				}}}})
		case p == "biz/client_ad_accounts" && r.Method == "POST":
			f.requested, f.requestForm = true, q.Encode()
			j(map[string]any{"access_status": "CLIENT_RESPONSE_PENDING"})
		case p == "biz/client_ad_accounts":
			if f.approved {
				j(map[string]any{"data": []any{map[string]any{"id": "act_7712345", "name": "Tallyfield ads"}}})
			} else {
				j(map[string]any{"data": []any{}})
			}
		case p == "biz/pending_client_ad_accounts":
			if f.requested && !f.approved {
				j(map[string]any{"data": []any{map[string]any{"id": "act_7712345", "name": "Tallyfield ads"}}})
			} else {
				j(map[string]any{"data": []any{}})
			}
		case p == "biz/client_instagram_assets":
			if f.igShared {
				j(map[string]any{"data": []any{map[string]any{"id": "asset9", "username": "Tallyfield"}}})
			} else {
				j(map[string]any{"data": []any{}})
			}
		case p == "biz/client_pages":
			j(map[string]any{"data": []any{}})
		case p == "me":
			j(map[string]any{"id": "su1"})
		case strings.HasSuffix(p, "/assigned_users") && r.Method == "POST":
			f.assignCalls++
			if f.denyAssign {
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"message":"(#200) Requires business_management permission to manage the object","code":200}}`))
				return
			}
			f.assigned[strings.TrimSuffix(p, "/assigned_users")] = q.Get("user") + "|" + q.Get("tasks") + "|" + q.Get("business")
			j(map[string]any{"success": true})
		case p == "ig1" && q.Get("fields") == "id":
			if f.assigned["asset9"] == "" {
				deny()
				return
			}
			j(map[string]any{"id": "ig1"})
		case p == "act_7712345" && q.Get("fields") == "id":
			if f.assigned["act_7712345"] == "" {
				deny()
				return
			}
			j(map[string]any{"id": "act_7712345"})
		case p == "ig1":
			j(map[string]any{"id": "ig1", "username": "tallyfield", "followers_count": 537})
		case p == "ig1/media":
			j(map[string]any{"data": []any{map[string]any{"id": "m1", "caption": "A ₹37,500 watch", "media_type": "VIDEO", "media_product_type": "REELS", "timestamp": now.Add(-48 * time.Hour).Format("2006-01-02T15:04:05-0700"), "permalink": "https://www.instagram.com/reel/AAA/"}}})
		case p == "m1/insights":
			j(map[string]any{"data": []any{map[string]any{"name": "reach", "values": []any{map[string]any{"value": 3355}}}}})
		case p == "ig1/insights":
			j(map[string]any{"data": []any{map[string]any{"name": "reach", "total_value": map[string]any{"value": 1053288}}}})
		case p == "act_7712345":
			j(map[string]any{"currency": "INR"})
		case p == "act_7712345/insights", p == "act_7712345/ads":
			j(map[string]any{"data": []any{}})
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"message":"unknown path ` + p + `","code":803}}`))
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func resetConnect() {
	previewMu.Lock()
	previewCache = map[string]*previewView{}
	previewMu.Unlock()
	connectMu.Lock()
	connectCache, pulling, notified, assignDenied, systemUser = map[string]connectState{}, map[string]bool{}, map[string]bool{}, false, ""
	connectMu.Unlock()
}

func TestEasyConnect(t *testing.T) {
	resetConnect()
	drive := newFakeDrive(t)
	fm := newFakeMetaConnect(t)
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: drive.URL + "/token", DriveURL: drive.URL + "/drive", UploadURL: drive.URL + "/upload"}
		d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "a@b.co", Scopes: "drive.file"})
		d.Meta = &meta.Client{Token: "tok", Business: "biz", Base: fm.URL, DiscoveryIG: "our"}
	})
	e.login(t)

	_, out := e.do(t, "POST", "/api/audits/new", map[string]any{"client": "Tallyfield", "handle": "instagram.com/tallyfield"}, true)
	a := out["audit"].(map[string]any)
	id, tok := a["_id"].(string), a["token"].(string)

	get := func(path string) (int, string) {
		res, err := http.Get(e.srv.URL + path)
		if err != nil {
			t.Fatal(err)
		}
		defer res.Body.Close()
		b, _ := io.ReadAll(res.Body)
		return res.StatusCode, string(b)
	}

	// 1. Public preview from the handle alone.
	_, page := get("/a/" + tok)
	for _, want := range []string{"Your public snapshot", "537", "Average likes", "80", "A ₹37,500 watch", "Connect in two steps"} {
		if !strings.Contains(page, want) {
			t.Fatalf("client page missing %q in %s", want, page[strings.Index(page, "public snapshot"):min(len(page), strings.Index(page, "public snapshot")+2500)])
		}
	}
	if fm.viewCountRefused == 0 {
		t.Fatal("the test should exercise the view_count fallback")
	}

	// 2. The client sends the ad account request.
	res, err := http.Post(e.srv.URL+"/a/"+tok+"/request", "application/json", strings.NewReader(`{"adAccount":"7712345"}`))
	if err != nil {
		t.Fatal(err)
	}
	var rq map[string]any
	json.NewDecoder(res.Body).Decode(&rq)
	res.Body.Close()
	if res.StatusCode != 200 || rq["adAccount"].(map[string]any)["ok"] != true {
		t.Fatalf("request: %d %v", res.StatusCode, rq)
	}
	if !strings.Contains(fm.requestForm, "adaccount_id=act_7712345") || !strings.Contains(fm.requestForm, "ANALYZE") || strings.Contains(fm.requestForm, "ADVERTISE") {
		t.Fatalf("request should ask for read-only access to act_7712345: %s", fm.requestForm)
	}
	if _, bad := get("/a/" + tok); !strings.Contains(bad, "value=\"7712345\"") {
		t.Fatal("the page should remember the ad account")
	}
	_, st := get("/a/" + tok + "/status")
	if !strings.Contains(st, `"adAccount":"requested"`) || !strings.Contains(st, `"instagram":"waiting"`) || !strings.Contains(st, "Access requested") {
		t.Fatalf("status after request: %s", st)
	}

	// 3. The client approves the request and shares Instagram: Studio assigns
	// both to its system user and pulls by itself.
	fm.mu.Lock()
	fm.approved, fm.igShared = true, true
	fm.mu.Unlock()
	_, out = e.do(t, "POST", "/api/audits/"+id+"/sync", nil, true)
	c := out["connect"].(map[string]any)
	if c["instagram"] != "connected" || c["adAccount"] != "connected" || c["pulling"] != true {
		t.Fatalf("after approval: %v", c)
	}
	fm.mu.Lock()
	if !strings.HasPrefix(fm.assigned["asset9"], "su1|") || !strings.Contains(fm.assigned["act_7712345"], "ANALYZE") || !strings.HasSuffix(fm.assigned["act_7712345"], "|biz") {
		t.Fatalf("assignments: %v", fm.assigned)
	}
	fm.mu.Unlock()
	deadline := time.Now().Add(5 * time.Second)
	for {
		_, out = e.do(t, "GET", "/api/audits/"+id, nil, true)
		au := out["audit"].(map[string]any)
		if strings.Contains(au["sources"].(string), "Instagram API") && au["status"] == "Data in" {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("the pull didn't happen: %v", au)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func TestCleanHandle(t *testing.T) {
	for in, want := range map[string]string{"@Tallyfield": "tallyfield", "https://www.instagram.com/tallyfield/?hl=en": "tallyfield", "instagram.com/tally.field_1": "tally.field_1", "bad handle!": "", "": ""} {
		if got := cleanHandle(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
}

// With the safer Employee role, Studio can't assign shared accounts to
// itself: it stops trying after the first refusal, emails Aftermorphe once
// per account with the page to assign it, and pulls once it's assigned.
func TestEasyConnectEmployeeRole(t *testing.T) {
	resetConnect()
	drive := newFakeDrive(t)
	fm := newFakeMetaConnect(t)
	fm.denyAssign, fm.approved, fm.igShared = true, true, true
	mail := &fakeMail{}
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: drive.URL + "/token", DriveURL: drive.URL + "/drive", UploadURL: drive.URL + "/upload"}
		d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "a@b.co", Scopes: "drive.file"})
		d.Meta = &meta.Client{Token: "tok", Business: "biz", Base: fm.URL, DiscoveryIG: "our"}
		d.Mailer = mail
	})
	e.login(t)
	_, out := e.do(t, "POST", "/api/audits/new", map[string]any{"client": "Tallyfield", "handle": "tallyfield"}, true)
	id, tok := out["audit"].(map[string]any)["_id"].(string), out["audit"].(map[string]any)["token"].(string)
	if res, err := http.Post(e.srv.URL+"/a/"+tok+"/request", "application/json", strings.NewReader(`{"adAccount":"7712345"}`)); err != nil || res.StatusCode != 200 {
		t.Fatalf("request: %v %v", err, res)
	}

	for i := 0; i < 3; i++ {
		_, out = e.do(t, "POST", "/api/audits/"+id+"/sync", nil, true)
	}
	c := out["connect"].(map[string]any)
	if c["instagram"] != "shared" || c["adAccount"] != "shared" || !strings.Contains(c["note"].(string), "emailed") {
		t.Fatalf("shared but not assignable: %v", c)
	}
	fm.mu.Lock()
	calls := fm.assignCalls
	fm.mu.Unlock()
	if calls != 1 {
		t.Fatalf("after the first refusal Studio should stop asking Meta: %d assign calls", calls)
	}
	deadline := time.Now().Add(3 * time.Second)
	for {
		mail.mu.Lock()
		n := len(mail.sent)
		var all string
		for _, m := range mail.sent {
			all += m
		}
		mail.mu.Unlock()
		if n == 2 {
			if !strings.Contains(all, "@Tallyfield") || !strings.Contains(all, "act_7712345") || !strings.Contains(all, "business_id=biz") {
				t.Fatalf("emails: %s", all)
			}
			break
		}
		if n > 2 || time.Now().After(deadline) {
			t.Fatalf("want one email per shared account, got %d", n)
		}
		time.Sleep(30 * time.Millisecond)
	}

	// Aftermorphe assigns them by hand: the next check connects and pulls.
	fm.mu.Lock()
	fm.assigned["asset9"], fm.assigned["act_7712345"] = "by hand", "by hand"
	fm.mu.Unlock()
	_, out = e.do(t, "POST", "/api/audits/"+id+"/sync", nil, true)
	c = out["connect"].(map[string]any)
	if c["instagram"] != "connected" || c["adAccount"] != "connected" || c["pulling"] != true {
		t.Fatalf("after assigning by hand: %v", c)
	}
	for deadline = time.Now().Add(5 * time.Second); ; time.Sleep(50 * time.Millisecond) {
		if _, o := e.do(t, "GET", "/api/audits/"+id, nil, true); strings.Contains(str(o["audit"].(map[string]any)["sources"]), "Instagram API") {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the pull didn't happen after assigning by hand")
		}
	}
}
