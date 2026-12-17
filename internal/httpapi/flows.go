package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/leadgen"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
)

// Workflows: graphs of blocks saved in the "flows" collection, run by hand,
// on a schedule (checked with the Instagram scheduler), by a webhook or
// when a lead arrives. Items flow from block to block; blocks with several
// outputs (If, Route by value, Check emails…) send each item out of one of
// them. Each run is logged in "flowruns". Emails to other people go out
// only through an "Email them" block, as an Outbox draft or a queued send
// that keeps to the admin's daily limit and skips unsubscribed people.

type flowStep struct {
	Node   string         `json:"node"`
	Type   string         `json:"type"`
	Name   string         `json:"name"`
	In     int            `json:"in"`
	Out    int            `json:"out"`
	Ports  map[string]int `json:"ports,omitempty"` // items out of each named output
	Failed int            `json:"failed,omitempty"`
	Ms     int64          `json:"ms"`
	Err    string         `json:"err,omitempty"`
	Note   string         `json:"note,omitempty"`
	Sample []flows.Item   `json:"sample,omitempty"`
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

// outs are a block's results by output name ("" is the main output).
type outs map[string][]flows.Item

func (o outs) add(port string, its ...flows.Item) { o[port] = append(o[port], its...) }

func (o outs) count() int {
	n := 0
	for _, v := range o {
		n += len(v)
	}
	return n
}

// flowRT is one run's state, shared by its blocks.
type flowRT struct {
	s      *server
	rec    coll.Rec
	set    flows.Settings
	val    *leadgen.Validator
	extra  map[string]any // {{workflow}}, {{run}}
	ai     int
	leads  int
	crawl  int
	http   int
	verify int
	mu     sync.Mutex
	optout map[string]bool
	sent   map[string]bool // addresses already in the Outbox
}

func (rt *flowRT) name() string { return str(rt.rec["name"]) }

// errLimit stops a block early without failing the run.
type errLimit struct{ what string }

func (e errLimit) Error() string { return e.what }

// itemErr is a failure for one item; failed items follow the block's
// "If it still fails" choice.
type itemFn func(ctx context.Context, i int, it flows.Item) (port string, out []flows.Item, err error)

// each runs fn on every item, workers at a time, keeping their order. It
// retries failures (the block's Retries) and then stops the run, skips the
// item or sends it out of the error output.
func (rt *flowRT) each(ctx context.Context, n flows.Node, in []flows.Item, workers int, fn itemFn) (o outs, failed int, note string, err error) {
	if workers < 1 {
		workers = 1
	}
	type res struct {
		port string
		out  []flows.Item
		err  error
	}
	results := make([]res, len(in))
	retries := int(math.Max(0, math.Min(flows.MaxRetries, flows.Num(n, "retries"))))
	var stop sync.Once
	var stopped error
	sem := make(chan struct{}, workers)
	var wg sync.WaitGroup
	cctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for i, it := range in {
		if cctx.Err() != nil {
			break
		}
		sem <- struct{}{}
		wg.Add(1)
		go func(i int, it flows.Item) {
			defer wg.Done()
			defer func() { <-sem }()
			var r res
			for try := 0; ; try++ {
				if cctx.Err() != nil {
					r.err = cctx.Err()
					break
				}
				r.port, r.out, r.err = fn(cctx, i, it)
				var lim errLimit
				if r.err == nil || errors.As(r.err, &lim) || try >= retries || permanent(r.err) {
					break
				}
				select {
				case <-cctx.Done():
				case <-time.After(time.Duration(2*(try+1)) * time.Second):
				}
			}
			var lim errLimit
			if errors.As(r.err, &lim) || (r.err != nil && flows.Str(n, "onError") == flows.ErrStop) {
				stop.Do(func() { stopped = r.err; cancel() })
			}
			results[i] = r
		}(i, it)
	}
	wg.Wait()
	o = outs{}
	var lim errLimit
	if stopped != nil && !errors.As(stopped, &lim) {
		return o, 0, "", stopped
	}
	for i, r := range results {
		switch {
		case r.err == nil:
			o.add(r.port, r.out...)
		case errors.As(r.err, &lim), errors.Is(r.err, context.Canceled):
		default:
			failed++
			if flows.Str(n, "onError") == flows.ErrRoute {
				e := flows.Copy(in[i])
				e["error"] = r.err.Error()
				o.add("error", e)
			}
			if note == "" {
				note = "first failure: " + r.err.Error()
			}
		}
	}
	if stopped != nil {
		note = strings.TrimSpace(stopped.Error() + ". " + note)
	}
	if ctx.Err() != nil {
		return o, failed, note, ctx.Err()
	}
	return o, failed, note, nil
}

// permanent errors aren't worth retrying.
func permanent(err error) bool {
	var ns interface{ NotSetUp() bool }
	if errors.As(err, &ns) {
		return true
	}
	m := err.Error()
	for _, w := range []string{"not set up", "isn't connected", "reconnect", "Connections", "no way to send", "doesn't look like"} {
		if strings.Contains(m, w) {
			return true
		}
	}
	return false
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
	set := s.flowSettings(ctx)
	rt := &flowRT{s: s, rec: rec, set: set, val: &leadgen.Validator{DNS: s.dns(), Rules: set.Rules()},
		extra: map[string]any{"workflow": str(rec["name"]), "run": run.Started}}
	order, _ := g.Order()
	if t := order[0]; t.Type == "trigger.manual" && len(start) == 1 && len(start[0]) == 0 {
		if its := flows.ParseItems(flows.Str(t, "items")); len(its) > 0 {
			start = its
		}
	}
	bufs := map[string]outs{order[0].ID: {"": start}}
	ends := 0
	failed := false
	for _, n := range order[1:] {
		var in []flows.Item
		for _, e := range g.InEdges(n.ID) {
			in = append(in, bufs[e.From][e.Port]...)
		}
		if capN := itemCap(n.Type); len(in) > capN {
			in = in[:capN]
		}
		st := flowStep{Node: n.ID, Type: n.Type, Name: flows.Label(n), In: len(in)}
		t := time.Now()
		var o outs
		switch {
		case failed:
			st.Note = "not run: an earlier block failed"
			o = outs{}
		case len(in) == 0:
			st.Note = "nothing came in"
			o = outs{}
		case n.Off:
			st.Note = "turned off: items passed straight through"
			o = outs{flows.Ports(n)[0]: in}
		default:
			o, st.Failed, st.Note, err = rt.block(ctx, n, in)
		}
		st.Ms = time.Since(t).Milliseconds()
		st.Out = o.count()
		if ps := flows.Ports(n); len(ps) > 1 || (len(ps) == 1 && ps[0] != "") {
			st.Ports = map[string]int{}
			for _, p := range ps {
				st.Ports[p] = len(o[p])
			}
		}
		for _, p := range flows.Ports(n) {
			for i := 0; i < len(o[p]) && len(st.Sample) < 3; i++ {
				st.Sample = append(st.Sample, trimItem(o[p][i]))
			}
		}
		bufs[n.ID] = o
		if !failed && err != nil {
			st.Err = err.Error()
			run.Status, run.Err = "Failed", flows.Label(n)+": "+err.Error()
			failed = true
		}
		hasOut := false
		for _, e := range g.Edges {
			if e.From == n.ID {
				hasOut = true
			}
		}
		if !hasOut {
			ends += st.Out
		}
		run.Steps = append(run.Steps, st)
		if ctx.Err() != nil && !failed {
			run.Status, run.Err, failed = "Failed", "ran out of time", true
		}
	}
	run.Items = ends
	if run.Status == "Done" && ends == 0 {
		run.Status = "Nothing to do"
	}
	s.saveRun(ctx, rec, &run, t0)
	return run
}

func trimItem(it flows.Item) flows.Item {
	o := flows.Item{}
	for k, v := range it {
		switch t := v.(type) {
		case string:
			if len(t) > 300 {
				v = t[:300] + "…"
			}
		case map[string]any, []any:
			if b, _ := json.Marshal(t); len(b) > 300 {
				v = string(b[:300]) + "…"
			}
		}
		o[k] = v
	}
	return o
}

func (s *server) saveRun(ctx context.Context, rec coll.Rec, run *flowRun, t0 time.Time) {
	run.Secs = math.Round(time.Since(t0).Seconds()*10) / 10
	ctx = context.WithoutCancel(ctx)
	steps, _ := json.Marshal(run.Steps)
	if len(steps) > 30000 { // keep the log inside Notion's field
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

func normName(s string) string {
	return strings.Join(strings.Fields(strings.ToLower(s)), " ")
}

// ---- HTTP ----

func (s *server) flowBlocks(w http.ResponseWriter, r *http.Request) {
	set := s.flowSettings(r.Context())
	provs := s.LLM.Providers()
	writeJSON(w, http.StatusOK, map[string]any{"blocks": flows.Blocks, "common": flows.Common, "ops": flows.RuleOps(), "filters": flows.Filters,
		"providers": provs, "aiDefault": s.defaultProvider(set), "maps": s.Places.Configured(), "gemini": s.Gemini.Enabled(),
		"email": s.AdminEmail != "" && (s.Mailer != nil || s.Google.Configured()), "gmail": s.Google.Configured(), "admin": s.AdminEmail,
		"verifier": s.Keys.Get("verifier", "key") != "", "finder": len(s.finders("")) > 0, "usPostal": strings.TrimSpace(s.flowSettings(r.Context()).USPostal) != "", "apify": s.Keys.Get("apify", "token") != "", "meta": s.Meta.Configured() && s.Keys.Get("meta", "account") != "", "slack": s.Keys.Get("slack", "webhook") != "", "telegram": s.Keys.Get("telegram", "token") != ""})
}

// flowCheck validates a graph before saving.
func (s *server) flowCheck(w http.ResponseWriter, r *http.Request) {
	var g flows.Graph
	if err := readJSON(w, r, &g, 128<<10); err != nil {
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

// runDueFlows sends queued outreach emails, then runs the scheduled
// workflows whose time has come. Called with the Instagram scheduler
// (every minute while an instance runs, and by Cloud Scheduler).
func (s *server) runDueFlows(ctx context.Context) (ran int) {
	if !s.flowMu.TryLock() {
		return 0
	}
	defer s.flowMu.Unlock()
	s.sendQueued(ctx)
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
		"website": l.Website, "city": l.City, "country": l.Country, "service": l.Service, "source": l.Source, "notes": l.Notes, "goals": l.Goals,
		"status": l.Stage, "temp": l.Temp, "tags": strings.Join(l.Tags, ", "), "nextAction": l.NextAction, "next": l.Next}
	if l.Budget != nil {
		it["budget"] = *l.Budget
	}
	if !l.CreatedAt.IsZero() {
		it["daysOld"] = math.Floor(time.Since(l.CreatedAt).Hours() / 24)
	}
	if !l.EditedAt.IsZero() {
		it["daysQuiet"] = math.Floor(time.Since(l.EditedAt).Hours() / 24)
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

// itemCap is how many items a block takes in one run: blocks that only
// reshape items take more (e.g. hundreds of ads before "Group by"); blocks
// that call out or cost money take fewer, and have their own limits too.
func itemCap(t string) int {
	switch t {
	case "group", "filter", "dedupe", "sort", "limit", "set", "split", "if", "switch", "sheets.write":
		return flows.MaxItems * 4
	}
	return flows.MaxItems
}
