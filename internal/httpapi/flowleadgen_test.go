package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/leadgen"
	"github.com/aftermorphe/aftermorphe-studio/internal/llm"
	"github.com/aftermorphe/aftermorphe-studio/internal/places"
)

type fakeDNS map[string][]string // domain → MX hosts ("" entry: A record only)

func (f fakeDNS) LookupMX(_ context.Context, d string) ([]*net.MX, error) {
	hs, ok := f[d]
	if !ok || (len(hs) == 1 && hs[0] == "") {
		return nil, &net.DNSError{Err: "no such host", Name: d, IsNotFound: true}
	}
	var out []*net.MX
	for _, h := range hs {
		out = append(out, &net.MX{Host: h + ".", Pref: 10})
	}
	return out, nil
}

func (f fakeDNS) LookupHost(_ context.Context, d string) ([]string, error) {
	if _, ok := f[d]; ok {
		return []string{"203.0.113.5"}, nil
	}
	return nil, &net.DNSError{Err: "no such host", Name: d, IsNotFound: true}
}

// fakeGoogle serves the token, Gmail send and the Sheets calls workflows use.
type fakeGoogle struct {
	*httptest.Server
	mu    sync.Mutex
	tabs  map[string][][]any
	mails []string
}

func newFakeGoogle(t *testing.T) *fakeGoogle {
	f := &fakeGoogle{tabs: map[string][][]any{"Sheet1": {{"City", "Niche", "Done"}, {"Ahmedabad", "gyms", ""}, {"Pune", "salons", "yes"}}}}
	cell := regexp.MustCompile(`^'?(.*?)'?(?:!A(\d+))?$`)
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		p := r.URL.Path
		switch {
		case p == "/token":
			_, _ = w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
		case p == "/gmail/users/me/messages/send":
			var m struct{ Raw string }
			_ = json.Unmarshal(b, &m)
			raw, _ := base64.RawURLEncoding.DecodeString(m.Raw)
			f.mails = append(f.mails, string(raw))
			_, _ = w.Write([]byte(`{"id":"m1"}`))
		case p == "/sheets/spreadsheets" && r.Method == "POST":
			var req struct {
				Sheets []struct{ Properties struct{ Title string } }
			}
			_ = json.Unmarshal(b, &req)
			for _, sh := range req.Sheets {
				f.tabs[sh.Properties.Title] = nil
			}
			_, _ = w.Write([]byte(`{"spreadsheetId":"SHEET1234567890abcdefghij","spreadsheetUrl":"https://docs.google.com/spreadsheets/d/SHEET1234567890abcdefghij/edit"}`))
		case p == "/sheets/spreadsheets/SHEET1234567890abcdefghij" && r.Method == "GET":
			var sh []any
			for _, name := range []string{"Sheet1", "Leads"} {
				if _, ok := f.tabs[name]; ok {
					sh = append(sh, map[string]any{"properties": map[string]any{"title": name}})
				}
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"sheets": sh})
		case p == "/sheets/spreadsheets/SHEET1234567890abcdefghij:batchUpdate":
			var req struct {
				Requests []struct {
					AddSheet struct {
						Properties struct{ Title string }
					}
				}
			}
			_ = json.Unmarshal(b, &req)
			f.tabs[req.Requests[0].AddSheet.Properties.Title] = nil
			_, _ = w.Write([]byte(`{}`))
		case p == "/sheets/spreadsheets/SHEET1234567890abcdefghij/values:batchUpdate":
			var req struct {
				Data []struct {
					Range  string
					Values [][]any
				}
			}
			_ = json.Unmarshal(b, &req)
			for _, d := range req.Data {
				m := cell.FindStringSubmatch(d.Range)
				var row int
				fmt.Sscan(m[2], &row)
				f.tabs[m[1]][row-1] = d.Values[0]
			}
			_, _ = w.Write([]byte(`{}`))
		case strings.HasPrefix(p, "/sheets/spreadsheets/SHEET1234567890abcdefghij/values/"):
			rng, _ := url.PathUnescape(strings.TrimPrefix(r.URL.EscapedPath(), "/sheets/spreadsheets/SHEET1234567890abcdefghij/values/"))
			app := strings.HasSuffix(rng, ":append")
			m := cell.FindStringSubmatch(strings.TrimSuffix(rng, ":append"))
			tab := m[1]
			switch {
			case r.Method == "GET":
				_ = json.NewEncoder(w).Encode(map[string]any{"values": f.tabs[tab]})
			case app:
				var v struct{ Values [][]any }
				_ = json.Unmarshal(b, &v)
				f.tabs[tab] = append(f.tabs[tab], v.Values...)
				_, _ = w.Write([]byte(`{}`))
			case r.Method == "PUT":
				var v struct{ Values [][]any }
				_ = json.Unmarshal(b, &v)
				var row int
				fmt.Sscan(m[2], &row)
				for len(f.tabs[tab]) < row {
					f.tabs[tab] = append(f.tabs[tab], nil)
				}
				f.tabs[tab][row-1] = v.Values[0]
				_, _ = w.Write([]byte(`{}`))
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestWorkflowLeadGenPipeline(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sfw":
			fmt.Fprint(w, `<html><head><title>SFW The Gym</title><meta name="description" content="Strength gym in Navrangpura"></head><body>
				<a href="/sfw/contact">Contact</a> Train with us. <a href="https://instagram.com/sfwgym">IG</a></body></html>`)
		case "/sfw/contact":
			fmt.Fprint(w, `<html><body>Write to <a href="mailto:owner@sfwgym.in">owner@sfwgym.in</a> or info@sentry.io · call 098765 43210</body></html>`)
		case "/flex":
			fmt.Fprint(w, `<html><head><title>Flex Fitness</title></head><body>Mail flex@nomail-domain.in</body></html>`)
		default:
			w.WriteHeader(404)
		}
	}))
	defer site.Close()
	maps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q struct{ TextQuery string }
		_ = json.NewDecoder(r.Body).Decode(&q)
		if q.TextQuery != "gyms in Ahmedabad" {
			_ = json.NewEncoder(w).Encode(map[string]any{"places": []any{}})
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"places": []any{
			map[string]any{"id": "p1", "displayName": map[string]any{"text": "SFW The Gym"}, "formattedAddress": "Navrangpura, Ahmedabad", "websiteUri": site.URL + "/sfw", "rating": 4.9, "userRatingCount": 393, "googleMapsUri": "https://maps.google.com/?cid=1", "businessStatus": "OPERATIONAL"},
			map[string]any{"id": "p2", "displayName": map[string]any{"text": "Flex Fitness"}, "websiteUri": site.URL + "/flex", "rating": 4.1, "userRatingCount": 40, "businessStatus": "OPERATIONAL"},
		}})
	}))
	defer maps.Close()
	var aiPrompts []string
	var aiMu sync.Mutex
	oa := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		aiMu.Lock()
		aiPrompts = append(aiPrompts, string(b))
		aiMu.Unlock()
		ans := `{"score": 82, "why": "Busy gym with great reviews and a thin website", "painPoint": "few online sign-ups", "opener": "Your 4.9 rating from 393 reviews stood out."}`
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": ans}}}})
	}))
	defer oa.Close()
	tg := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/botTOK/sendMessage" {
			w.WriteHeader(404)
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer tg.Close()
	g := newFakeGoogle(t)

	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setupWith(t, func(d *Deps) {
		d.Places = &places.Client{Key: func() string { return "mk" }, Base: maps.URL}
		d.Fetch = &leadgen.Fetcher{AllowPrivate: true}
		d.DNS = fakeDNS{"sfwgym.in": {"mx.zoho.in"}}
		d.LLM = &llm.Client{Keys: func(p, f string) string {
			if p == "openai" && f == "key" {
				return "sk"
			}
			return ""
		}, OpenAIBase: oa.URL}
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: g.URL + "/token", GmailURL: g.URL + "/gmail", SheetsURL: g.URL + "/sheets"}
		_ = d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "studio@aftermorphe.com"})
		d.TelegramBase = tg.URL
	})
	srv.fastAI = true
	if err := srv.Keys.Set(t.Context(), "telegram", map[string]string{"token": "TOK", "chat": "42"}); err != nil {
		t.Fatal(err)
	}
	e.login(t)

	// Admin settings: OpenAI by default, send any time, reply to the agency.
	_, cur := e.do(t, "GET", "/api/flows/settings", nil, true)
	set := cur["settings"].(map[string]any)
	set["aiProvider"], set["sendFrom"], set["sendTo"], set["replyTo"], set["gapSecs"] = "openai", "00:00", "23:59", "hello@aftermorphe.com", 5.0
	if resp, _ := e.do(t, "PUT", "/api/flows/settings", set, true); resp.StatusCode != 200 {
		t.Fatalf("settings: %d", resp.StatusCode)
	}
	if resp, _ := e.do(t, "PUT", "/api/flows/settings", map[string]any{"replyTo": "not an email"}, true); resp.StatusCode != 400 {
		t.Fatalf("bad reply-to accepted: %d", resp.StatusCode)
	}

	sheet := "https://docs.google.com/spreadsheets/d/SHEET1234567890abcdefghij/edit#gid=0"
	gr := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual"},
		{ID: "r", Type: "sheets.read", Cfg: map[string]any{"sheet": sheet, "rules": "Done | is empty |"}},
		{ID: "m", Type: "maps.search", Cfg: map[string]any{"query": "{{Niche}} in {{City}}", "noWebsite": false}},
		{ID: "d", Type: "dedupe", Cfg: map[string]any{"key": "{{placeId}}"}},
		{ID: "c", Type: "web.crawl"},
		{ID: "v", Type: "email.validate"},
		{ID: "s", Type: "ai.score"},
		{ID: "i", Type: "if", Cfg: map[string]any{"rules": "score | at least | 70"}},
		{ID: "f", Type: "set", Cfg: map[string]any{"fields": "firstName = {{email | email_name}}"}},
		{ID: "w", Type: "sheets.write", Cfg: map[string]any{"sheet": sheet, "tab": "Leads"}},
		{ID: "x", Type: "email.send"},
		{ID: "n", Type: "notify.chat", Cfg: map[string]any{"text": "{{count}} drafted: {{names}}"}},
		{ID: "bad", Type: "sheets.write", Cfg: map[string]any{"sheet": sheet, "tab": "Leads", "columns": "Key = {{placeId}}\nBusiness = {{name}}\nEmail check = {{emailStatus}}\nWhy = {{emailReasons}}"}},
	}, Edges: []flows.Edge{{From: "t", To: "r"}, {From: "r", To: "m"}, {From: "m", To: "d"}, {From: "d", To: "c"}, {From: "c", To: "v"},
		{From: "v", Port: "valid", To: "s"}, {From: "s", To: "i"}, {From: "i", Port: "yes", To: "f"}, {From: "f", To: "w"}, {From: "w", To: "x"}, {From: "x", To: "n"},
		{From: "v", Port: "invalid", To: "bad"}}}
	if err := gr.Check(); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(gr)
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "Gym leads", "graph": string(gb), "trigger": "trigger.manual"}, true)
	id := rec["_id"].(string)

	_, run := e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	if run["status"] != "Done" {
		t.Fatalf("run: %v", run)
	}
	steps := map[string]map[string]any{}
	for _, s := range run["steps"].([]any) {
		st := s.(map[string]any)
		steps[st["node"].(string)] = st
	}
	if steps["r"]["out"].(float64) != 1 || steps["m"]["out"].(float64) != 2 {
		t.Fatalf("read/search: %v / %v", steps["r"], steps["m"])
	}
	if p := steps["v"]["ports"].(map[string]any); p["valid"].(float64) != 1 || p["invalid"].(float64) != 1 {
		t.Fatalf("email check ports: %v", steps["v"])
	}
	if p := steps["i"]["ports"].(map[string]any); p["yes"].(float64) != 1 {
		t.Fatalf("if: %v", steps["i"])
	}
	if !strings.Contains(steps["x"]["note"].(string), "1 drafted") {
		t.Fatalf("email: %v", steps["x"])
	}
	if len(aiPrompts) != 1 || !strings.Contains(aiPrompts[0], "Strength gym in Navrangpura") || !strings.Contains(aiPrompts[0], "Indian small") {
		t.Fatalf("AI prompt: %v", aiPrompts)
	}

	// The sheet has headers and one row per business, valid and not.
	g.mu.Lock()
	leadsTab := g.tabs["Leads"]
	g.mu.Unlock()
	if len(leadsTab) != 3 || leadsTab[0][0] != "Key" {
		t.Fatalf("sheet: %v", leadsTab)
	}
	head := map[string]int{}
	for i, h := range leadsTab[0] {
		head[h.(string)] = i
	}
	byName := map[any][]any{}
	for _, r := range leadsTab[1:] {
		byName[r[head["Business"]]] = r
	}
	if r := byName["SFW The Gym"]; r == nil || r[head["Email"]] != "owner@sfwgym.in" || r[head["Tier"]] != "HOT" || r[head["Phone"]] != "'+919876543210" {
		t.Fatalf("row: %v (head %v)", r, head)
	}
	if r := byName["Flex Fitness"]; r == nil || r[head["Email check"]] != "invalid" {
		t.Fatalf("bad row: %v", r)
	}

	// The draft waits in the Outbox, with the signature and an unsubscribe link.
	_, ob := e.do(t, "GET", "/api/outbox", nil, true)
	ems := ob["emails"].([]any)
	if len(ems) != 1 {
		t.Fatalf("outbox: %v", ob)
	}
	d := ems[0].(map[string]any)
	body := d["body"].(string)
	if d["status"] != "Draft" || d["to"] != "owner@sfwgym.in" || !strings.Contains(body, "Hi Owner,") || !strings.Contains(body, "4.9 rating") || !strings.Contains(body, "/u/") {
		t.Fatalf("draft: %v", d)
	}

	// A second run updates the same row and doesn't draft the email again.
	_, run2 := e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	g.mu.Lock()
	n := len(g.tabs["Leads"])
	g.mu.Unlock()
	if run2["status"] != "Done" || n != 3 {
		t.Fatalf("second run: %v, rows %d", run2["status"], n)
	}
	for _, s := range run2["steps"].([]any) {
		if st := s.(map[string]any); st["node"] == "x" && !strings.Contains(st["note"].(string), "already emailed") {
			t.Fatalf("repeat email: %v", st)
		}
	}

	// Approve it: the scheduler sends it with Reply-To and one-click unsubscribe.
	if _, res := e.do(t, "POST", "/api/outbox/act", map[string]any{"ids": []string{d["_id"].(string)}, "do": "queue"}, true); res["done"].(float64) != 1 {
		t.Fatalf("queue: %v", res)
	}
	if n := srv.sendQueued(t.Context()); n != 1 {
		t.Fatalf("sent %d", n)
	}
	g.mu.Lock()
	mail := strings.Join(g.mails, "\n")
	g.mu.Unlock()
	if !strings.Contains(mail, "To: owner@sfwgym.in") || !strings.Contains(mail, "Reply-To: hello@aftermorphe.com") || !strings.Contains(mail, "List-Unsubscribe: <https://aftermorphe.test/u/") {
		t.Fatalf("mail: %s", mail)
	}

	// Unsubscribing: the page asks first, the button records it.
	link := regexp.MustCompile(`https://aftermorphe\.test(/u/[A-Za-z0-9_.-]+)`).FindStringSubmatch(body)[1]
	resp, err := http.Get(e.srv.URL + link)
	if err != nil || resp.StatusCode != 200 {
		t.Fatalf("unsub page: %v %v", err, resp)
	}
	resp, _ = http.Post(e.srv.URL+link, "application/x-www-form-urlencoded", nil)
	b, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || !strings.Contains(string(b), "unsubscribed") || !srv.optedOut()["owner@sfwgym.in"] {
		t.Fatalf("unsub: %d %s", resp.StatusCode, b)
	}
	if resp, _ := http.Get(e.srv.URL + link + "x"); resp.StatusCode != 404 {
		t.Fatalf("forged link: %d", resp.StatusCode)
	}
}

func TestWorkflowBranchesErrorsAndWebhook(t *testing.T) {
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer s3cret" || r.URL.Path == "/x" {
			w.WriteHeader(401)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"plan":"pro"}]}`))
	}))
	defer api.Close()
	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setupWith(t, func(d *Deps) { d.Fetch = &leadgen.Fetcher{AllowPrivate: true} })
	if err := srv.Keys.Set(t.Context(), "flowsecrets", map[string]string{"n1": "myapi", "v1": "s3cret"}); err != nil {
		t.Fatal(err)
	}
	e.login(t)
	gr := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual", Cfg: map[string]any{"items": "name = A\ntier = HOT\nurl = " + api.URL + "\n\nname = B\ntier = cold\nurl = " + api.URL + "/x\n\nname = C\ntier = MEH\nurl = ftp://nope"}},
		{ID: "sw", Type: "switch"},
		{ID: "h", Type: "http.request", Cfg: map[string]any{"url": "{{url}}", "headers": "Authorization = Bearer {{secret.myapi}}", "onError": flows.ErrRoute}},
		{ID: "ok", Type: "set", Cfg: map[string]any{"fields": "plan = {{response.data.0.plan | upper}}"}},
		{ID: "bad", Type: "set", Cfg: map[string]any{"fields": "failed = yes"}},
		{ID: "o", Type: "limit"},
	}, Edges: []flows.Edge{{From: "t", To: "sw"}, {From: "sw", Port: "HOT", To: "h"}, {From: "sw", Port: "COLD", To: "h"}, {From: "sw", Port: "other", To: "h"},
		{From: "h", To: "ok"}, {From: "h", Port: "error", To: "bad"}, {From: "ok", To: "o"}}}
	if err := gr.Check(); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(gr)
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "Branches", "graph": string(gb), "trigger": "trigger.manual"}, true)
	_, run := e.do(t, "POST", "/api/flows/"+rec["_id"].(string)+"/run", nil, true)
	byNode := map[string]map[string]any{}
	for _, x := range run["steps"].([]any) {
		byNode[x.(map[string]any)["node"].(string)] = x.(map[string]any)
	}
	sw, h, ok := byNode["sw"], byNode["h"], byNode["ok"]
	if p := sw["ports"].(map[string]any); p["HOT"].(float64) != 1 || p["COLD"].(float64) != 1 || p["other"].(float64) != 1 {
		t.Fatalf("switch: %v", sw)
	}
	if p := h["ports"].(map[string]any); p[""].(float64) != 1 || p["error"].(float64) != 2 || h["failed"].(float64) != 2 {
		t.Fatalf("http: %v", h)
	}
	if s := ok["sample"].([]any)[0].(map[string]any); s["plan"] != "PRO" {
		t.Fatalf("set from response: %v", ok)
	}
	if strings.Contains(fmt.Sprint(run), "s3cret") {
		t.Fatal("secret leaked into the run log")
	}

	// A webhook workflow runs with the posted JSON; a wrong signature is refused.
	wg := flows.Graph{Nodes: []flows.Node{{ID: "t", Type: "trigger.webhook"}, {ID: "l", Type: "lead.add", Cfg: map[string]any{"temp": "Warm"}}},
		Edges: []flows.Edge{{From: "t", To: "l"}}}
	wb, _ := json.Marshal(wg)
	_, wr := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "Form", "graph": string(wb), "trigger": "trigger.webhook", "on": true}, true)
	wid := wr["_id"].(string)
	_, link := e.do(t, "GET", "/api/flows/"+wid+"/hook", nil, true)
	u := strings.Replace(link["url"].(string), "https://aftermorphe.test", e.srv.URL, 1)
	if resp, _ := http.Post(u+"x", "application/json", strings.NewReader(`{}`)); resp.StatusCode != 404 {
		t.Fatalf("bad sig: %d", resp.StatusCode)
	}
	resp, _ := http.Post(u, "application/json", strings.NewReader(`[{"name":"Hook Co","email":"a@hook.co"}]`))
	if resp.StatusCode != 202 {
		t.Fatalf("hook: %d", resp.StatusCode)
	}
	mu, _ := flowLocks.LoadOrStore(wid, &sync.Mutex{})
	for i := 0; i < 200; i++ { // wait for the background run
		all, _ := e.store.List()
		found := false
		for _, l := range all {
			found = found || l.Name == "Hook Co"
		}
		if found && mu.(*sync.Mutex).TryLock() {
			mu.(*sync.Mutex).Unlock()
			return
		}
		select {
		case <-t.Context().Done():
		default:
		}
		<-timeAfter(20)
	}
	t.Fatal("webhook lead not added")
}

func timeAfter(ms int) <-chan time.Time { return time.After(time.Duration(ms) * time.Millisecond) }

func TestWorkflowDecisionMakerAndSourceRow(t *testing.T) {
	finder := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in struct{ Domain string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		switch in.Domain {
		case "good.in":
			_, _ = w.Write([]byte(`{"email":"ceo@good.in","email_status":"valid","person_full_name":"Asha Rao","person_job_title":"CEO"}`))
		case "maybe.in":
			_, _ = w.Write([]byte(`{"email":"x@maybe.in","email_status":"risky","person_full_name":"X Y"}`))
		default:
			_, _ = w.Write([]byte(`{"email":null,"email_status":"not_found"}`))
		}
	}))
	defer finder.Close()
	g := newFakeGoogle(t)
	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setupWith(t, func(d *Deps) {
		d.FinderBase = finder.URL
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: g.URL + "/token", SheetsURL: g.URL + "/sheets"}
		_ = d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "studio@aftermorphe.com"})
	})
	if err := srv.Keys.Set(t.Context(), "emailfinder", map[string]string{"service": "anymailfinder", "key": "k"}); err != nil {
		t.Fatal(err)
	}
	e.login(t)
	sheet := "https://docs.google.com/spreadsheets/d/SHEET1234567890abcdefghij/edit"
	gr := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual"},
		{ID: "r", Type: "sheets.read", Cfg: map[string]any{"sheet": sheet, "tab": "Sheet1", "rules": "Done | is empty |"}},
		{ID: "s", Type: "set", Cfg: map[string]any{"fields": "website = https://www.good.in/about\nsite2 = maybe.in"}},
		{ID: "f", Type: "email.find"},
		{ID: "w", Type: "sheets.write", Cfg: map[string]any{"sheet": sheet, "tab": "Sheet1", "mode": "Update the row it came from", "columns": "Done = {{dmName}}"}},
		{ID: "m", Type: "set", Cfg: map[string]any{"fields": "website = {{site2}}"}},
		{ID: "f2", Type: "email.find"},
	}, Edges: []flows.Edge{{From: "t", To: "r"}, {From: "r", To: "s"}, {From: "s", To: "f"}, {From: "f", Port: "valid", To: "w"}, {From: "s", To: "m"}, {From: "m", To: "f2"}}}
	if err := gr.Check(); err != nil {
		t.Fatal(err)
	}
	gb, _ := json.Marshal(gr)
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "DM", "graph": string(gb), "trigger": "trigger.manual"}, true)
	_, run := e.do(t, "POST", "/api/flows/"+rec["_id"].(string)+"/run", nil, true)
	by := map[string]map[string]any{}
	for _, x := range run["steps"].([]any) {
		by[x.(map[string]any)["node"].(string)] = x.(map[string]any)
	}
	if run["status"] != "Done" || by["f"]["ports"].(map[string]any)["valid"].(float64) != 1 || by["f2"]["ports"].(map[string]any)["risky"].(float64) != 1 {
		t.Fatalf("run: %v", run)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	rows := g.tabs["Sheet1"]
	if rows[1][2] != "Asha Rao" || rows[1][0] != "Ahmedabad" || rows[2][2] != "yes" {
		t.Fatalf("source rows: %v", rows)
	}
}

func TestWorkflowApifyGroupAndNewSheet(t *testing.T) {
	var gotInput []string
	apify := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/acts/automation-lab~facebook-ads-library/run-sync-get-dataset-items" || r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(404)
			return
		}
		b, _ := io.ReadAll(r.Body)
		gotInput = append(gotInput, string(b))
		var in struct{ SearchQueries []string }
		_ = json.Unmarshal(b, &in)
		ad := func(page, id, start string, f float64) map[string]any {
			return map[string]any{"pageName": page, "pageId": id, "startDate": start, "linkUrl": "https://www." + strings.ToLower(page) + ".in/p?x=1", "bodyText": "Ad from " + page + " " + start,
				"adDetails": map[string]any{"advertiser": map[string]any{"instagramUsername": strings.ToLower(page), "instagramFollowers": f}}}
		}
		if in.SearchQueries[0] == "Skincare" {
			_ = json.NewEncoder(w).Encode([]any{ad("Glowly", "1", "2026-11-01", 4200), ad("Glowly", "1", "2026-10-01", 4200), ad("Glowly", "1", "2026-12-01", 4200), ad("BigBrand", "2", "2026-12-10", 2e6)})
			return
		}
		_ = json.NewEncoder(w).Encode([]any{ad("PumpGym", "3", "2026-12-14", 900)})
	}))
	defer apify.Close()
	g := newFakeGoogle(t)
	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setupWith(t, func(d *Deps) {
		d.ApifyBase = apify.URL
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: g.URL + "/token", SheetsURL: g.URL + "/sheets"}
		_ = d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "studio@aftermorphe.com"})
	})
	if err := srv.Keys.Set(t.Context(), "apify", map[string]string{"token": "tok"}); err != nil {
		t.Fatal(err)
	}
	e.login(t)
	gr := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual", Cfg: map[string]any{"items": "Niche = Skincare\n\nNiche = Gym"}},
		{ID: "a", Type: "apify.run"},
		{ID: "s", Type: "set", Cfg: map[string]any{"fields": "igFollowers = {{adDetails.advertiser.instagramFollowers}}\ndomain = {{linkUrl | domain}}"}},
		{ID: "g", Type: "group"},
		{ID: "d", Type: "set", Cfg: map[string]any{"fields": "daysAdvertising = {{firstStartDate | days_since}}"}},
		{ID: "f", Type: "filter", Cfg: map[string]any{"rules": "igFollowers | at least | 100\nigFollowers | at most | 10000\ndomain | is not one of | instagram.com, facebook.com"}},
	}, Edges: []flows.Edge{{From: "t", To: "a"}, {From: "a", To: "s"}, {From: "s", To: "g"}, {From: "g", To: "d"}, {From: "d", To: "f"}}}
	gb, _ := json.Marshal(gr)
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "Ads", "graph": string(gb), "trigger": "trigger.manual"}, true)
	_, run := e.do(t, "POST", "/api/flows/"+rec["_id"].(string)+"/run", nil, true)
	by := map[string]map[string]any{}
	for _, x := range run["steps"].([]any) {
		by[x.(map[string]any)["node"].(string)] = x.(map[string]any)
	}
	if run["status"] != "Done" || len(gotInput) != 2 || !strings.Contains(gotInput[0], `"country":"IN"`) || by["a"]["out"].(float64) != 5 || by["g"]["out"].(float64) != 3 || by["f"]["out"].(float64) != 2 {
		t.Fatalf("run %v / inputs %v", run, gotInput)
	}
	var glowly map[string]any
	for _, x := range by["f"]["sample"].([]any) {
		if x.(map[string]any)["pageName"] == "Glowly" {
			glowly = x.(map[string]any)
		}
	}
	if glowly == nil || glowly["adsRunning"].(float64) != 3 || glowly["firstStartDate"] != "2026-10-01" || glowly["lastStartDate"] != "2026-12-01" || glowly["domain"] != "glowly.in" || glowly["daysAdvertising"].(float64) < 70 {
		t.Fatalf("group: %v", glowly)
	}

	// A new sheet with the workflow's tabs and headers.
	_, ns := e.do(t, "POST", "/api/flows/sheet", map[string]any{"title": "Ads leads", "tabs": []string{"Niches", "Brands"}, "headers": [][]string{{"Niche", "Country", "Status"}, {"Brand", "Email"}}, "rows": [][]any{{"Skincare", "IN", "run"}}}, true)
	if ns["id"] == nil {
		t.Fatalf("new sheet: %v", ns)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.tabs["Niches"]) != 2 || g.tabs["Brands"][0][0] != "Brand" {
		t.Fatalf("tabs: %v", g.tabs)
	}
}

func TestWorkflowUSFinderChainAndUSEmail(t *testing.T) {
	calls := []string{}
	var mu sync.Mutex
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		calls = append(calls, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/v5.1/find-email/decision-maker": // AnyMail finds nobody
			_, _ = w.Write([]byte(`{"email":null,"email_status":"not_found"}`))
		case "/api/search/employees":
			if r.Header.Get("Authorization") != "Bearer fm" {
				w.WriteHeader(401)
				return
			}
			_, _ = w.Write([]byte(`[{"name":"Dana Smith","jobTitle":"Founder"}]`))
		case "/api/search/name":
			_, _ = w.Write([]byte(`{"contact":{"name":"Dana Smith","email":"Dana@acme.com"}}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer fake.Close()
	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setupWith(t, func(d *Deps) {
		d.FinderBase = fake.URL
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}}
	})
	_ = srv.Keys.Set(t.Context(), "emailfinder", map[string]string{"service": "anymailfinder", "key": "k"})
	_ = srv.Keys.Set(t.Context(), "findymail", map[string]string{"key": "fm"})
	e.login(t)
	gr := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual", Cfg: map[string]any{"items": "name = Acme\nwebsite = https://acme.com"}},
		{ID: "f", Type: "email.find"},
		{ID: "u", Type: "email.send.us", Cfg: map[string]any{"onlyValid": false, "body": "Hi {{firstName}}, hello."}},
	}, Edges: []flows.Edge{{From: "t", To: "f"}, {From: "f", Port: "valid", To: "u"}}}
	gb, _ := json.Marshal(gr)
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "US", "graph": string(gb), "trigger": "trigger.manual"}, true)
	id := rec["_id"].(string)
	_, run := e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	if run["status"] != "Failed" || !strings.Contains(fmt.Sprint(run["error"]), "postal address") {
		t.Fatalf("US email without a postal address should fail: %v", run)
	}
	_, cur := e.do(t, "GET", "/api/flows/settings", nil, true)
	set := cur["settings"].(map[string]any)
	set["usPostal"] = "Aftermorphe, 1234 Example St, Suite 5, Wilmington, DE 19801, USA"
	e.do(t, "PUT", "/api/flows/settings", set, true)
	_, run = e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	if run["status"] != "Done" {
		t.Fatalf("run: %v", run)
	}
	note := run["steps"].([]any)[0].(map[string]any)["note"].(string)
	if !strings.Contains(note, "findymail 1") {
		t.Fatalf("finder note: %s (calls %v)", note, calls)
	}
	_, ob := e.do(t, "GET", "/api/outbox", nil, true)
	d := ob["emails"].([]any)[0].(map[string]any)
	if d["region"] != "US" || d["to"] != "dana@acme.com" || !strings.Contains(d["body"].(string), "Hi Dana,") || !strings.Contains(d["body"].(string), "Wilmington, DE") {
		t.Fatalf("US draft: %v", d)
	}
	if len(ob["regions"].([]any)) != 2 {
		t.Fatalf("regions: %v", ob["regions"])
	}
}
