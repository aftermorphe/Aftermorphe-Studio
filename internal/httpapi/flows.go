package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
)

// Workflows: graphs of blocks saved in the "flows" collection, run by hand,
// on a schedule (checked with the Instagram scheduler) or when a lead
// arrives. Each run is logged in "flowruns". Blocks only act inside Studio
// (leads, tasks) or email the admin; nothing is sent to other people.

type flowStep struct {
	Node   string       `json:"node"`
	Type   string       `json:"type"`
	Name   string       `json:"name"`
	In     int          `json:"in"`
	Out    int          `json:"out"`
	Ms     int64        `json:"ms"`
	Err    string       `json:"err,omitempty"`
	Note   string       `json:"note,omitempty"`
	Sample []flows.Item `json:"sample,omitempty"`
}

type flowRun struct {
	ID      string     `json:"id,omitempty"`
	Flow    string     `json:"flow"`
	Status  string     `json:"status"`
	Why     string     `json:"why"`
	Started string     `json:"started"`
	Secs    float64    `json:"secs"`
	Items   int        `json:"items"`
	Err     string     `json:"error,omitempty"`
	Steps   []flowStep `json:"steps"`
}

var flowLocks sync.Map // flow id → *sync.Mutex: one run of a workflow at a time

func parseGraph(rec coll.Rec) (flows.Graph, error) {
	var g flows.Graph
	raw := str(rec["graph"])
	if strings.TrimSpace(raw) == "" {
		return g, errors.New("this workflow has no blocks yet")
	}
	if err := json.Unmarshal([]byte(raw), &g); err != nil {
		return g, errors.New("the workflow's blocks couldn't be read")
	}
	return g, g.Check()
}

// runFlow runs one workflow with the trigger's items and logs the run.
func (s *server) runFlow(ctx context.Context, rec coll.Rec, start []flows.Item, why string) flowRun {
	id := str(rec["_id"])
	run := flowRun{Flow: id, Why: why, Started: time.Now().In(ist).Format("2006-01-02 15:04:05"), Status: "Done"}
	t0 := time.Now()
	mu, _ := flowLocks.LoadOrStore(id, &sync.Mutex{})
	if !mu.(*sync.Mutex).TryLock() {
		run.Status, run.Err = "Failed", "this workflow is already running"
		return run
	}
	defer mu.(*sync.Mutex).Unlock()

	g, err := parseGraph(rec)
	if err != nil {
		run.Status, run.Err = "Failed", err.Error()
		s.saveRun(ctx, rec, &run, t0)
		return run
	}
	order, _ := g.Order()
	out := map[string][]flows.Item{order[0].ID: start}
	budget := &flowBudget{}
	last := 0
	for _, n := range order[1:] {
		var in []flows.Item
		for _, from := range g.Inputs(n.ID) {
			in = append(in, out[from]...)
		}
		if len(in) > flows.MaxItems {
			in = in[:flows.MaxItems]
		}
		b, _ := flows.Find(n.Type)
		st := flowStep{Node: n.ID, Type: n.Type, Name: b.Name, In: len(in)}
		t := time.Now()
		var res []flows.Item
		if len(in) == 0 {
			st.Note = "nothing came in"
		} else {
			res, st.Note, err = s.runBlock(ctx, rec, n, in, budget)
		}
		st.Ms = time.Since(t).Milliseconds()
		st.Out = len(res)
		for i := 0; i < len(res) && i < 3; i++ {
			st.Sample = append(st.Sample, trimItem(res[i]))
		}
		out[n.ID] = res
		last = len(res)
		if err != nil {
			st.Err = err.Error()
			run.Steps = append(run.Steps, st)
			run.Status, run.Err = "Failed", b.Name+": "+err.Error()
			break
		}
		run.Steps = append(run.Steps, st)
		if ctx.Err() != nil {
			run.Status, run.Err = "Failed", "ran out of time"
			break
		}
	}
	run.Items = last
	if run.Status == "Done" && last == 0 {
		run.Status = "Nothing to do"
	}
	s.saveRun(ctx, rec, &run, t0)
	return run
}

func trimItem(it flows.Item) flows.Item {
	o := flows.Item{}
	for k, v := range it {
		if t, ok := v.(string); ok && len(t) > 300 {
			v = t[:300] + "…"
		}
		o[k] = v
	}
	return o
}

func (s *server) saveRun(ctx context.Context, rec coll.Rec, run *flowRun, t0 time.Time) {
	run.Secs = math.Round(time.Since(t0).Seconds()*10) / 10
	ctx = context.WithoutCancel(ctx)
	steps, _ := json.Marshal(run.Steps)
	for len(steps) > 30000 && len(run.Steps) > 0 { // keep the log inside Notion's field
		for i := range run.Steps {
			run.Steps[i].Sample = nil
		}
		steps, _ = json.Marshal(run.Steps)
		if len(steps) > 30000 {
			steps = []byte("[]")
		}
	}
	status := run.Status
	msg := status
	if run.Err != "" {
		msg += ": " + run.Err
	}
	r, err := s.Coll.Create(ctx, "flowruns", coll.Rec{"title": str(rec["name"]) + " · " + run.Started, "flow": run.Flow, "status": status,
		"started": run.Started, "why": run.Why, "items": float64(run.Items), "secs": run.Secs, "log": string(steps)})
	if err == nil {
		run.ID = str(r["_id"])
	} else {
		s.Log.Warn("workflow run not logged", "err", logErr(err))
	}
	up := plain(rec)
	up["lastRun"], up["lastStatus"] = run.Started, msg
	if len(msg) > 300 {
		up["lastStatus"] = msg[:300]
	}
	if _, err := s.Coll.Update(ctx, "flows", str(rec["_id"]), up); err != nil {
		s.Log.Warn("workflow not updated", "err", logErr(err))
	}
}

type flowBudget struct{ ai, leads int }

// runBlock runs one block on its items. note explains what it did.
func (s *server) runBlock(ctx context.Context, rec coll.Rec, n flows.Node, in []flows.Item, b *flowBudget) (out []flows.Item, note string, err error) {
	switch n.Type {
	case "maps.search":
		q := flows.Fill(flows.Str(n, "query"), in[0], nil)
		max := int(flows.Num(n, "max"))
		if max <= 0 || max > flows.MaxPlaces {
			max = 20
		}
		noWeb, minR, minN := flows.Bool(n, "noWebsite"), flows.Num(n, "minRating"), flows.Num(n, "minReviews")
		fetch := max
		if noWeb {
			fetch = flows.MaxPlaces // most results have a website: look further to find enough without
		}
		ps, err := s.Places.Search(ctx, q, fetch)
		if err != nil {
			return nil, "", err
		}
		for _, p := range ps {
			if (noWeb && p.Website != "") || p.Rating < minR || p.Reviews < minN {
				continue
			}
			out = append(out, flows.Item{"name": p.Name, "address": p.Address, "phone": p.Phone, "website": p.Website,
				"rating": p.Rating, "reviews": p.Reviews, "maps": p.MapsURL, "placeId": p.ID})
			if len(out) >= max {
				break
			}
		}
		return out, fmt.Sprintf("searched “%s”: %d found, %d kept", q, len(ps), len(out)), nil

	case "filter":
		f, op, v := flows.Str(n, "field"), flows.Str(n, "op"), flows.Str(n, "value")
		for _, it := range in {
			if flows.Keep(it, f, op, v) {
				out = append(out, it)
			}
		}
		return out, "", nil

	case "limit":
		k := int(flows.Num(n, "n"))
		if k <= 0 {
			k = 10
		}
		return in[:min(k, len(in))], "", nil

	case "dedupe":
		all, _ := s.Store.List()
		names := map[string]bool{}
		for _, l := range all {
			for _, v := range []string{l.Company, l.Name} {
				if v = normName(v); v != "" {
					names[v] = true
				}
			}
		}
		for _, it := range in {
			if _, dup := s.Store.FindDuplicate(str(it["email"]), str(it["phone"])); dup {
				continue
			}
			if names[normName(str(it["name"]))] {
				continue
			}
			out = append(out, it)
		}
		return out, fmt.Sprintf("%d already in Leads", len(in)-len(out)), nil

	case "ai.write":
		if !s.Gemini.Enabled() {
			return nil, "", gemini.ErrNoKey
		}
		prompt, field := flows.Str(n, "prompt"), strings.TrimSpace(flows.Str(n, "field"))
		if field == "" {
			field = "message"
		}
		for i, it := range in {
			if b.ai >= flows.MaxAI {
				return out, fmt.Sprintf("stopped at %d: the limit per run", flows.MaxAI), nil
			}
			if i > 0 { // the free tier allows about 10 requests a minute
				select {
				case <-ctx.Done():
					return out, "", ctx.Err()
				case <-time.After(6500 * time.Millisecond):
				}
			}
			b.ai++
			ans, err := s.Gemini.Generate(ctx, gemini.Ask{
				System: "You write short marketing text for Aftermorphe, a growth agency in Kolkata, India. Answer with only the text asked for: no preamble, no quotes, no notes.",
				Parts:  []gemini.Part{gemini.Text(flows.Fill(prompt, it, nil))}, MaxOut: 800})
			if err != nil {
				return out, "", err
			}
			o := flows.Item{}
			for k, v := range it {
				o[k] = v
			}
			o[field] = strings.TrimSpace(ans.Text)
			out = append(out, o)
		}
		return out, "", nil

	case "lead.add":
		added := 0
		for _, it := range in {
			if b.leads >= flows.MaxLeads {
				return out, fmt.Sprintf("stopped at %d: the limit per run", flows.MaxLeads), nil
			}
			name := strings.TrimSpace(str(it["name"]))
			if name == "" {
				continue
			}
			if _, dup := s.Store.FindDuplicate(str(it["email"]), str(it["phone"])); dup {
				continue
			}
			l := leads.Lead{Name: name, Company: firstNonEmpty(str(it["company"]), name), Phone: str(it["phone"]), Email: str(it["email"]),
				Website: str(it["website"]), City: str(it["city"]), Service: flows.Str(n, "service"), Temp: flows.Str(n, "temp"),
				Source: "Cold outreach", Campaign: str(rec["name"]), Tags: []string{"workflow"}, Notes: flows.Fill(flows.Str(n, "notes"), it, nil)}
			saved, err := s.Store.Create(ctx, l, "Workflow: "+str(rec["name"]))
			if err != nil {
				return out, "", err
			}
			b.leads++
			added++
			o := flows.Item{}
			for k, v := range it {
				o[k] = v
			}
			o["leadId"] = saved.ID
			out = append(out, o)
		}
		return out, fmt.Sprintf("%d added", added), nil

	case "task.add":
		due := time.Now().In(ist).AddDate(0, 0, int(flows.Num(n, "due"))).Format("2006-01-02")
		for _, it := range in {
			r, err := s.Coll.Create(ctx, "tasks", coll.Rec{"title": flows.Fill(flows.Str(n, "title"), it, nil), "due": due,
				"priority": flows.Str(n, "priority"), "notes": flows.Fill(flows.Str(n, "notes"), it, nil)})
			if err != nil {
				return out, "", err
			}
			o := flows.Item{}
			for k, v := range it {
				o[k] = v
			}
			o["taskId"] = str(r["_id"])
			out = append(out, o)
		}
		return out, "", nil

	case "report":
		days := int(flows.Num(n, "days"))
		if days <= 0 {
			days = 7
		}
		text, subject := s.flowReport(ctx, days)
		return []flows.Item{{"subject": subject, "report": text}}, "", nil

	case "email.me":
		if s.AdminEmail == "" {
			return nil, "", errors.New("Studio has no admin email to send to")
		}
		extra := map[string]any{"count": len(in), "workflow": str(rec["name"])}
		subject := strings.TrimSpace(flows.Fill(flows.Str(n, "subject"), in[0], extra))
		var body strings.Builder
		if intro := flows.Fill(flows.Str(n, "intro"), in[0], extra); strings.TrimSpace(intro) != "" {
			body.WriteString(intro + "\n\n")
		}
		for _, it := range in {
			body.WriteString(strings.TrimSpace(flows.Fill(flows.Str(n, "each"), it, extra)) + "\n\n")
			if body.Len() > flows.MaxEmailLen {
				body.WriteString("…and more in Studio.\n")
				break
			}
		}
		body.WriteString("— Sent by the “" + str(rec["name"]) + "” workflow in Aftermorphe Studio.")
		if err := s.sendAdmin(ctx, subject, body.String()); err != nil {
			return nil, "", err
		}
		return in, "sent to " + s.AdminEmail, nil
	}
	return nil, "", fmt.Errorf("Studio can't run %q blocks", n.Type)
}

func normName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// sendAdmin emails the admin and reports whether it went (alert doesn't).
func (s *server) sendAdmin(ctx context.Context, subject, body string) error {
	if s.Mailer != nil {
		return s.Mailer.Send(ctx, s.AdminEmail, subject, body)
	}
	if s.Google.Configured() {
		_, err := s.Google.SendEmail(ctx, google.Email{To: []string{s.AdminEmail}, Subject: subject, Body: body, FromName: "Aftermorphe Studio"})
		return err
	}
	return errors.New("no way to send email: connect Gmail or set up SMTP")
}

// flowReport writes a plain-text Instagram and ads summary.
func (s *server) flowReport(ctx context.Context, days int) (text, subject string) {
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	var b strings.Builder
	period := fmt.Sprintf("%s – %s", since.In(ist).Format("2 Jan"), until.In(ist).Format("2 Jan 2006"))
	b.WriteString("Aftermorphe · last " + fmt.Sprint(days) + " days (" + period + ")\n\n")
	if ig := s.Keys.Get("meta", "account"); ig != "" && s.Meta.Configured() {
		t, err := s.Meta.AccountTotals(ctx, ig, since, until)
		b.WriteString("INSTAGRAM\n")
		if err != nil {
			b.WriteString("Couldn't read Instagram: " + err.Error() + "\n")
		} else {
			labels := map[string]string{"reach": "Accounts reached", "views": "Views", "accounts_engaged": "Accounts engaged", "total_interactions": "Interactions",
				"profile_views": "Profile visits", "website_clicks": "Website taps", "likes": "Likes", "comments": "Comments", "saves": "Saves", "shares": "Shares", "follows_and_unfollows": "Net follows"}
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				l := labels[k]
				if l == "" {
					l = k
				}
				b.WriteString(fmt.Sprintf("%-18s %s\n", l+":", flows.ValueText(math.Round(t[k]))))
			}
		}
		b.WriteString("\n")
	}
	if act := s.Keys.Get("meta", "adAccount"); act != "" && s.Meta.Configured() {
		preset := map[int]string{7: "7", 14: "14", 30: "30"}[days]
		if preset == "" {
			preset = "7"
		}
		tr, err := s.Meta.Manage(ctx, act, preset)
		b.WriteString("ADS\n")
		if err != nil {
			b.WriteString("Couldn't read ads: " + err.Error() + "\n")
		} else {
			var spend, imp, clk float64
			res := map[string]float64{}
			for _, c := range tr.Campaigns {
				spend, imp, clk = spend+c.Spend, imp+c.Impr, clk+c.Clicks
				if c.Results > 0 {
					res[c.ResultType] += c.Results
				}
			}
			b.WriteString(fmt.Sprintf("Spend:             %s %s\nImpressions:       %s\nLink clicks:       %s\n", tr.Currency, flows.ValueText(math.Round(spend)), flows.ValueText(imp), flows.ValueText(clk)))
			for k, v := range res {
				b.WriteString(fmt.Sprintf("%-18s %s\n", k+":", flows.ValueText(v)))
			}
			type cs struct {
				name  string
				spend float64
			}
			var top []cs
			for _, c := range tr.Campaigns {
				if c.Spend > 0 {
					top = append(top, cs{c.Name, c.Spend})
				}
			}
			sort.Slice(top, func(i, j int) bool { return top[i].spend > top[j].spend })
			if len(top) > 0 {
				b.WriteString("Top campaigns:\n")
				for _, c := range top[:min(3, len(top))] {
					b.WriteString(fmt.Sprintf("  • %s — %s %s\n", c.name, tr.Currency, flows.ValueText(math.Round(c.spend))))
				}
			}
		}
		b.WriteString("\n")
	}
	if !s.Meta.Configured() {
		b.WriteString("Meta isn't connected, so there are no Instagram or ads numbers.\n")
	}
	ls, _ := s.Store.List()
	n := 0
	for _, l := range ls {
		if l.CreatedAt.After(since) {
			n++
		}
	}
	b.WriteString(fmt.Sprintf("LEADS\nNew leads: %d\n", n))
	return b.String(), "Aftermorphe report · " + period
}

// ---- HTTP ----

func (s *server) flowBlocks(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"blocks": flows.Blocks, "maps": s.Places.Configured(), "gemini": s.Gemini.Enabled(),
		"email": s.AdminEmail != "" && (s.Mailer != nil || s.Google.Configured()), "admin": s.AdminEmail})
}

// flowCheck validates a graph before saving.
func (s *server) flowCheck(w http.ResponseWriter, r *http.Request) {
	var g flows.Graph
	if err := readJSON(w, r, &g, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if err := g.Check(); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	t, _ := g.Trigger()
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "trigger": t.Type})
}

func (s *server) flowRec(id string) (coll.Rec, bool) {
	recs, err := s.Coll.List("flows")
	if err != nil {
		return nil, false
	}
	for _, r := range recs {
		if str(r["_id"]) == id {
			return r, true
		}
	}
	return nil, false
}

// flowRunNow runs a workflow straight away and waits for it (up to 9 min).
func (s *server) flowRunNow(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.flowRec(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such workflow.")
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 9*time.Minute)
	defer cancel()
	start := []flows.Item{{}}
	if g, err := parseGraph(rec); err == nil {
		if t, _ := g.Trigger(); t.Type == "trigger.lead" { // try it on the newest lead
			if ls, _ := s.Store.List(); len(ls) > 0 {
				sort.Slice(ls, func(i, j int) bool { return ls[i].CreatedAt.After(ls[j].CreatedAt) })
				start = []flows.Item{leadItem(ls[0])}
			}
		}
	}
	run := s.runFlow(ctx, rec, start, "Run now by "+s.user(r))
	writeJSON(w, http.StatusOK, run)
}

func (s *server) flowRuns(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	recs, err := s.Coll.List("flowruns")
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	var out []flowRun
	for _, x := range recs {
		if str(x["flow"]) != id {
			continue
		}
		fr := flowRun{ID: str(x["_id"]), Flow: id, Status: str(x["status"]), Why: str(x["why"]), Started: str(x["started"])}
		if v, ok := x["items"].(float64); ok {
			fr.Items = int(v)
		}
		if v, ok := x["secs"].(float64); ok {
			fr.Secs = v
		}
		_ = json.Unmarshal([]byte(str(x["log"])), &fr.Steps)
		for _, st := range fr.Steps {
			if st.Err != "" {
				fr.Err = st.Name + ": " + st.Err
			}
		}
		out = append(out, fr)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started > out[j].Started })
	if len(out) > 25 {
		out = out[:25]
	}
	writeJSON(w, http.StatusOK, map[string]any{"runs": out})
}

// ---- triggers ----

// runDueFlows runs the scheduled workflows whose time has come. Called with
// the Instagram scheduler (every minute while an instance runs, and by
// Cloud Scheduler).
func (s *server) runDueFlows(ctx context.Context) (ran int) {
	if !s.flowMu.TryLock() {
		return 0
	}
	defer s.flowMu.Unlock()
	_ = s.Coll.Fresh(ctx, "flows", 30*time.Second)
	recs, err := s.Coll.List("flows")
	if err != nil {
		return 0
	}
	now := time.Now()
	for _, rec := range recs {
		if b, _ := rec["on"].(bool); !b {
			continue
		}
		g, err := parseGraph(rec)
		if err != nil {
			continue
		}
		t, _ := g.Trigger()
		slot, due := flows.Due(t, str(rec["lastSlot"]), now, ist)
		if !due {
			continue
		}
		up := plain(rec) // claim the slot first, so the run isn't repeated
		up["lastSlot"] = slot
		saved, err := s.Coll.Update(ctx, "flows", str(rec["_id"]), up)
		if err != nil {
			continue
		}
		s.runFlow(ctx, saved, []flows.Item{{"slot": slot}}, "Schedule · "+slot)
		ran++
	}
	return ran
}

func leadItem(l leads.Lead) flows.Item {
	it := flows.Item{"leadId": l.ID, "name": l.Name, "company": l.Company, "email": l.Email, "phone": l.Phone, "instagram": l.Instagram,
		"website": l.Website, "city": l.City, "country": l.Country, "service": l.Service, "source": l.Source, "notes": l.Notes, "goals": l.Goals}
	if l.Budget != nil {
		it["budget"] = *l.Budget
	}
	return it
}

// onNewLead starts the workflows that begin with "New lead". Leads added
// by a workflow (tagged "workflow") don't start them, so workflows can't
// feed each other in a loop.
func (s *server) onNewLead(l leads.Lead) {
	for _, t := range l.Tags {
		if t == "workflow" {
			return
		}
	}
	recs, err := s.Coll.List("flows")
	if err != nil {
		return
	}
	for _, rec := range recs {
		if b, _ := rec["on"].(bool); !b || str(rec["trigger"]) != "trigger.lead" {
			continue
		}
		go func(rec coll.Rec) {
			ctx, cancel := context.WithTimeout(context.Background(), 8*time.Minute)
			defer cancel()
			s.runFlow(ctx, rec, []flows.Item{leadItem(l)}, "New lead · "+l.Name)
		}(rec)
	}
}
