package httpapi

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/places"
)

func TestWorkflowFindLocalBusinesses(t *testing.T) {
	maps := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Goog-Api-Key") != "mk" || !strings.Contains(r.Header.Get("X-Goog-FieldMask"), "places.websiteUri") {
			w.WriteHeader(403)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"places": []any{
			map[string]any{"id": "p1", "displayName": map[string]any{"text": "SFW The Gym"}, "formattedAddress": "Navrangpura, Ahmedabad", "internationalPhoneNumber": "+91 98765 43210", "rating": 4.9, "userRatingCount": 393, "googleMapsUri": "https://maps.google.com/?cid=1", "businessStatus": "OPERATIONAL"},
			map[string]any{"id": "p2", "displayName": map[string]any{"text": "Has A Site Fitness"}, "websiteUri": "https://site.example", "rating": 4.5, "userRatingCount": 100, "businessStatus": "OPERATIONAL"},
			map[string]any{"id": "p3", "displayName": map[string]any{"text": "Already Known Gym"}, "internationalPhoneNumber": "+91 90000 00000", "rating": 4.2, "userRatingCount": 50, "businessStatus": "OPERATIONAL"},
			map[string]any{"id": "p4", "displayName": map[string]any{"text": "Closed Gym"}, "businessStatus": "CLOSED_PERMANENTLY"},
		}})
	}))
	defer maps.Close()
	var prompts []string
	gem := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		prompts = append(prompts, string(b))
		_ = json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"text": "Hi there! Want a website?"}}}}}})
	}))
	defer gem.Close()

	var srv *server
	e := setupWith(t, func(d *Deps) {
		d.Places = &places.Client{Key: func() string { return "mk" }, Base: maps.URL}
		d.Gemini = &gemini.Client{KeyFunc: func() string { return "k" }, Base: gem.URL}
	})
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	_ = srv
	e.login(t)
	// a lead that already exists, by phone
	if _, err := e.store.Create(t.Context(), leads.Lead{Name: "Old", Phone: "+91 90000 00000"}, "test"); err != nil {
		t.Fatal(err)
	}
	g := flows.Graph{Nodes: []flows.Node{
		{ID: "t", Type: "trigger.manual"},
		{ID: "m", Type: "maps.search", Cfg: map[string]any{"query": "gyms in Ahmedabad", "max": 10.0, "noWebsite": true}},
		{ID: "d", Type: "dedupe"},
		{ID: "a", Type: "ai.write"},
		{ID: "l", Type: "lead.add"},
		{ID: "x", Type: "email.me"},
	}, Edges: []flows.Edge{{From: "t", To: "m"}, {From: "m", To: "d"}, {From: "d", To: "a"}, {From: "a", To: "l"}, {From: "l", To: "x"}}}
	gb, _ := json.Marshal(g)

	_, chk := e.do(t, "POST", "/api/flows/check", g, true)
	if chk["ok"] != true || chk["trigger"] != "trigger.manual" {
		t.Fatalf("check: %v", chk)
	}
	_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": "Gyms without websites", "graph": string(gb), "trigger": "trigger.manual"}, true)
	id := rec["_id"].(string)

	resp, run := e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	if resp.StatusCode != 200 || run["status"] != "Done" || run["items"].(float64) != 1 {
		t.Fatalf("run: %d %v", resp.StatusCode, run)
	}
	steps := run["steps"].([]any)
	if len(steps) != 5 || steps[0].(map[string]any)["out"].(float64) != 2 || steps[1].(map[string]any)["out"].(float64) != 1 {
		t.Fatalf("steps: %v", steps)
	}
	if len(prompts) != 1 || !strings.Contains(prompts[0], "SFW The Gym") || !strings.Contains(prompts[0], "393") {
		t.Fatalf("prompt not filled: %v", prompts)
	}
	all, _ := e.store.List()
	var found leads.Lead
	for _, l := range all {
		if l.Name == "SFW The Gym" {
			found = l
		}
	}
	if found.ID == "" || found.Source != "Cold outreach" || len(found.Tags) != 1 || !strings.Contains(found.Notes, "Want a website?") || found.Phone == "" {
		t.Fatalf("lead: %+v", found)
	}
	if m := e.mail.last(t); !strings.HasPrefix(m, "me@aftermorphe.com|") || !strings.Contains(m, "SFW The Gym") {
		t.Fatalf("email: %q", m)
	}
	_, runs := e.do(t, "GET", "/api/flows/"+id+"/runs", nil, true)
	if rs := runs["runs"].([]any); len(rs) != 1 || rs[0].(map[string]any)["status"] != "Done" {
		t.Fatalf("runs: %v", runs)
	}
	// a second run finds nothing new: the gym is now a lead
	_, run2 := e.do(t, "POST", "/api/flows/"+id+"/run", nil, true)
	if run2["status"] != "Nothing to do" {
		t.Fatalf("second run: %v", run2)
	}
}

func TestWorkflowBlocksAndBadGraph(t *testing.T) {
	e := setup(t)
	e.login(t)
	_, b := e.do(t, "GET", "/api/flows/blocks", nil, true)
	if len(b["blocks"].([]any)) < 10 || b["maps"] != false {
		t.Fatalf("blocks: %v", b)
	}
	_, chk := e.do(t, "POST", "/api/flows/check", flows.Graph{Nodes: []flows.Node{{ID: "m", Type: "maps.search"}}}, true)
	if chk["ok"] != false || !strings.Contains(chk["error"].(string), "start block") {
		t.Fatalf("bad graph: %v", chk)
	}
	if resp, _ := e.do(t, "POST", "/api/flows/nope/run", nil, true); resp.StatusCode != 404 {
		t.Fatalf("missing flow: %d", resp.StatusCode)
	}
}

func TestWorkflowLeadAndScheduleTriggers(t *testing.T) {
	var srv *server
	newHook = func(s *server) { srv = s }
	defer func() { newHook = nil }()
	e := setup(t)
	e.login(t)
	mk := func(name string, g flows.Graph) string {
		gb, _ := json.Marshal(g)
		t0, _ := g.Trigger()
		_, rec := e.do(t, "POST", "/api/c/flows", map[string]any{"name": name, "graph": string(gb), "trigger": t0.Type, "on": true}, true)
		return rec["_id"].(string)
	}
	mk("Lead follow-up", flows.Graph{Nodes: []flows.Node{{ID: "t", Type: "trigger.lead"}, {ID: "k", Type: "task.add", Cfg: map[string]any{"title": "Reply to {{name}}"}}},
		Edges: []flows.Edge{{From: "t", To: "k"}}})
	now := time.Now().In(ist).Add(-2 * time.Minute)
	mk("Morning", flows.Graph{Nodes: []flows.Node{{ID: "t", Type: "trigger.schedule", Cfg: map[string]any{"days": []any{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}, "time": now.Format("15:04")}},
		{ID: "k", Type: "task.add", Cfg: map[string]any{"title": "Morning check"}}}, Edges: []flows.Edge{{From: "t", To: "k"}}})

	if resp, _ := e.do(t, "POST", "/api/leads", map[string]any{"name": "Priya Shah", "email": "priya@example.com", "status": "New"}, true); resp.StatusCode != 201 {
		t.Fatalf("lead: %d", resp.StatusCode)
	}
	tasks := func() []string {
		recs, _ := srv.Coll.List("tasks")
		var out []string
		for _, r := range recs {
			out = append(out, str(r["title"]))
		}
		return out
	}
	for i := 0; i < 100 && !strings.Contains(strings.Join(tasks(), "|"), "Reply to Priya Shah"); i++ {
		time.Sleep(20 * time.Millisecond)
	}
	if !strings.Contains(strings.Join(tasks(), "|"), "Reply to Priya Shah") {
		t.Fatalf("lead trigger didn't run: %v", tasks())
	}
	if n := srv.runDueFlows(t.Context()); n != 1 {
		t.Fatalf("scheduled runs: %d", n)
	}
	if n := srv.runDueFlows(t.Context()); n != 0 {
		t.Fatalf("ran the same slot twice: %d", n)
	}
	if c := strings.Count(strings.Join(tasks(), "|"), "Morning check"); c != 1 {
		t.Fatalf("morning tasks: %d", c)
	}
}
