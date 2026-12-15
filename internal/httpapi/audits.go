package httpapi

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/pptx"
)

// An audit's data lives in the Studio Drive folder as JSON: every pull or
// upload saves a new data file (so history survives Meta's 90-day limit),
// and the worked-out report and written analysis are saved alongside. The
// Notion record points at the latest files.

type auditView struct {
	Report  audit.Report   `json:"report"`
	Writeup *audit.Writeup `json:"writeup,omitempty"`
}

type auditCacheT struct {
	mu sync.Mutex
	m  map[string]auditView // by report file id
}

func (c *auditCacheT) get(id string) (auditView, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.m[id]
	return v, ok
}

func (c *auditCacheT) put(id string, v auditView) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.m == nil || len(c.m) > 200 {
		c.m = map[string]auditView{}
	}
	c.m[id] = v
}

func newToken() string {
	b := make([]byte, 18)
	rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

func (s *server) auditByID(id string) (coll.Rec, bool) {
	list, err := s.Coll.List("audits")
	if err != nil {
		return nil, false
	}
	for _, r := range list {
		if r["_id"] == id {
			return r, true
		}
	}
	return nil, false
}

func (s *server) auditByToken(tok string) (coll.Rec, bool) {
	if len(tok) < 16 {
		return nil, false
	}
	list, err := s.Coll.List("audits")
	if err != nil {
		return nil, false
	}
	for _, r := range list {
		t, _ := r["token"].(string)
		if t != "" && subtle.ConstantTimeCompare([]byte(t), []byte(tok)) == 1 {
			return r, true
		}
	}
	return nil, false
}

// saveAudit writes changes onto an audit (Update replaces every field, so
// the current values are carried over).
// auditWriteMu serialises audit saves: Update replaces every field, so two
// saves built from different copies (a background pull and the client's own
// request, say) would otherwise undo each other.
var auditWriteMu sync.Mutex

// saveAudit applies changes on top of the latest copy of the audit.
func (s *server) saveAudit(ctx context.Context, rec coll.Rec, changes map[string]any) (coll.Rec, error) {
	auditWriteMu.Lock()
	defer auditWriteMu.Unlock()
	if cur, ok := s.auditByID(str(rec["_id"])); ok {
		rec = cur
	}
	in := coll.Rec{}
	for k, v := range rec {
		if !strings.HasPrefix(k, "_") {
			in[k] = v
		}
	}
	for k, v := range changes {
		in[k] = v
	}
	in["updated"] = time.Now().UTC().Format(time.RFC3339)
	return s.Coll.Update(ctx, "audits", str(rec["_id"]), in)
}

// auditBrand is whose Drive folder an audit's files go in: the client, or the
// @handle for a prospect with no name.
func auditBrand(rec coll.Rec) string {
	if n := strings.TrimSpace(str(rec["client"])); n != "" {
		return n
	}
	if h := strings.TrimPrefix(strings.TrimSpace(str(rec["handle"])), "@"); h != "" {
		return "@" + h
	}
	return "Unnamed audits"
}

func auditName(rec coll.Rec) string {
	n := strings.TrimSpace(str(rec["client"]))
	if h := strings.TrimSpace(str(rec["handle"])); h != "" {
		if n != "" {
			n += " "
		}
		n += "@" + strings.TrimPrefix(h, "@")
	}
	if n == "" {
		n = "Audit"
	}
	return n
}

func (s *server) loadDataset(ctx context.Context, rec coll.Rec) (audit.Dataset, error) {
	var d audit.Dataset
	id := str(rec["dataFile"])
	if id == "" {
		return d, nil
	}
	b, _, err := s.Google.Download(ctx, id)
	if err != nil {
		return d, fmt.Errorf("couldn't read the audit data from Drive: %w", err)
	}
	if err := json.Unmarshal(b, &d); err != nil {
		return d, errors.New("the audit data file in Drive is damaged")
	}
	return d, nil
}

// storeJSON saves audit data in the brand's "06 Audits" folder (a client's,
// a prospect's or Aftermorphe's own).
func (s *server) storeJSON(ctx context.Context, client, name string, v any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	f, err := s.saveMedia(ctx, client, "audits", name, "application/json", bytes.NewReader(b))
	if err != nil {
		return "", err
	}
	return f.ID, nil
}

// addData merges new data into the audit's dataset, saves it as a new file
// in Drive and moves the audit to "Data in".
func (s *server) addData(ctx context.Context, rec coll.Rec, nd audit.Dataset, extra map[string]any) (coll.Rec, audit.Dataset, error) {
	d, err := s.loadDataset(ctx, rec)
	if err != nil {
		return nil, d, err
	}
	d.Merge(nd)
	fid, err := s.storeJSON(ctx, auditBrand(rec), fmt.Sprintf("Audit data – %s – %s.json", auditName(rec), time.Now().In(ist).Format("2006-01-02 1504")), d)
	if err != nil {
		return nil, d, fmt.Errorf("couldn't save the audit data to Drive: %w", err)
	}
	ch := map[string]any{"dataFile": fid, "sources": strings.Join(d.Sources, ", ")}
	if st := str(rec["status"]); (st == "" || st == "Waiting for data" || st == "Access requested" || st == "Access given") && !publicOnly(nd) {
		ch["status"] = "Data in" // a public preview alone isn't the client's data
	}
	if h := str(rec["handle"]); h == "" && d.Account.Username != "" {
		ch["handle"] = d.Account.Username
	}
	for k, v := range extra {
		ch[k] = v
	}
	out, err := s.saveAudit(ctx, rec, ch)
	return out, d, err
}

// publicOnly reports whether a dataset holds nothing but the public preview.
func publicOnly(d audit.Dataset) bool {
	for _, src := range d.Sources {
		if src != "Instagram public profile" {
			return false
		}
	}
	return len(d.Sources) > 0
}

func (s *server) loadView(ctx context.Context, rec coll.Rec) (auditView, bool) {
	id := str(rec["reportFile"])
	if id == "" {
		return auditView{}, false
	}
	if v, ok := s.auditCache.get(id); ok {
		return v, true
	}
	b, _, err := s.Google.Download(ctx, id)
	if err != nil {
		return auditView{}, false
	}
	var v auditView
	if json.Unmarshal(b, &v) != nil {
		return auditView{}, false
	}
	s.auditCache.put(id, v)
	return v, true
}

// auditWriter picks the model for written analyses: Claude when an
// Anthropic key is set, otherwise OpenAI's director model.
func (s *server) auditWriter() (audit.Writer, string) {
	if s.AI.Enabled() {
		return func(ctx context.Context, sys, prompt string) (string, error) {
			return s.AI.Text(ctx, sys, prompt, 8000, 4*time.Minute)
		}, "Claude (" + s.AI.Model + ")"
	}
	if s.Images.Enabled() {
		m := s.Images.DirectorModel
		if m == "" {
			m = "chat-latest"
		}
		return s.Images.Respond, "OpenAI (" + m + ")"
	}
	return nil, ""
}

// auditSkill is the playbook: the one asked for, else your own skill whose
// name mentions an Instagram, social or Meta audit, else the built-in one.
func (s *server) auditSkill(ctx context.Context, want string) (id, name, text string) {
	if want != "" {
		if sk, ok := s.findSkill(ctx, want); ok {
			return sk.ID, sk.Name, sk.Instructions
		}
	}
	var builtin [3]string
	for _, sk := range s.allSkills(ctx) {
		if sk.ID == "b-audit" {
			builtin = [3]string{sk.ID, sk.Name, sk.Instructions}
		}
		if n := strings.ToLower(sk.Name); sk.Src != "Built in" && strings.Contains(n, "audit") &&
			(strings.Contains(n, "insta") || strings.Contains(n, "social") || strings.Contains(n, "meta") || strings.Contains(n, "reel")) && strings.TrimSpace(sk.Instructions) != "" {
			return sk.ID, sk.Name, sk.Instructions
		}
	}
	return builtin[0], builtin[1], builtin[2]
}

func (s *server) auditSkills(ctx context.Context) []map[string]string {
	out := []map[string]string{}
	for _, sk := range s.allSkills(ctx) {
		if sk.Src == "Built in" && sk.ID != "b-audit" {
			continue
		}
		out = append(out, map[string]string{"id": sk.ID, "name": sk.Name})
	}
	return out
}

func days(rec coll.Rec) int {
	n := int(toNum(rec["days"]))
	if n < 7 || n > 365 {
		return 90
	}
	return n
}

func toNum(v any) float64 {
	switch x := v.(type) {
	case float64:
		return x
	case int:
		return float64(x)
	case json.Number:
		f, _ := x.Float64()
		return f
	}
	return 0
}

// analyzeAudit works out the report and, when write is set, the written
// analysis; it saves both to Drive and marks the audit Ready.
func (s *server) analyzeAudit(ctx context.Context, rec coll.Rec, write bool, skill string) (coll.Rec, auditView, error) {
	d, err := s.loadDataset(ctx, rec)
	if err != nil {
		return nil, auditView{}, err
	}
	if len(d.Posts) == 0 && len(d.Ads) == 0 {
		return nil, auditView{}, errors.New("there's no data yet: pull it from Meta or upload the client's exports first")
	}
	since := time.Now().AddDate(0, 0, -days(rec))
	r := audit.Analyze(d, since, time.Now())
	if r.Posts == 0 && len(d.Posts) > 0 {
		r = audit.Analyze(d, time.Time{}, time.Time{}) // exports may be older than the period
		r.Notes = append(r.Notes, "No posts fell in the last "+fmt.Sprint(days(rec))+" days, so all posts in the data were used.")
	}
	v := auditView{Report: r}
	if old, ok := s.loadView(ctx, rec); ok && !write {
		v.Writeup = old.Writeup
	}
	ch := map[string]any{}
	if write {
		wr, model := s.auditWriter()
		if wr == nil {
			return nil, v, errors.New("no AI is set up for the written analysis: add ANTHROPIC_API_KEY (Claude) or OPENAI_API_KEY on the server")
		}
		sid, sname, stext := s.auditSkill(ctx, skill)
		w, err := audit.Write(ctx, wr, r, str(rec["client"]), stext)
		if err != nil {
			return nil, v, err
		}
		w.Model, w.Skill = model, sname
		v.Writeup = &w
		ch["writeup"] = clipStr(w.Markdown(), 32000)
		ch["headline"] = clipStr(w.Headline, 500)
		ch["skill"] = sid
	}
	fid, err := s.storeJSON(ctx, auditBrand(rec), fmt.Sprintf("Audit report – %s – %s.json", auditName(rec), time.Now().In(ist).Format("2006-01-02 1504")), v)
	if err != nil {
		return nil, v, fmt.Errorf("couldn't save the report to Drive: %w", err)
	}
	s.auditCache.put(fid, v)
	ch["reportFile"] = fid
	if v.Writeup != nil && str(rec["status"]) != "Shared" {
		ch["status"] = "Ready"
	}
	out, err := s.saveAudit(ctx, rec, ch)
	return out, v, err
}

// ---- admin API ----

func (s *server) auditsMeta(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{"configured": s.Meta.Configured(), "business": "", "skills": s.auditSkills(r.Context())}
	_, writer := s.auditWriter()
	out["writer"] = writer
	if s.Meta != nil {
		out["business"] = s.Meta.Business
	}
	if s.Meta.Configured() && r.URL.Query().Get("assets") == "1" {
		igs, ads, err := s.Meta.Assets(r.Context())
		out["instagram"], out["adAccounts"] = igs, ads
		if err != nil {
			out["error"] = err.Error()
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) auditsNew(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Client, Handle, Notes string
		Days                  int
	}
	if err := readJSON(w, r, &in, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	h := strings.TrimPrefix(strings.TrimSpace(in.Handle), "@")
	if strings.TrimSpace(in.Client) == "" && h == "" {
		writeErr(w, http.StatusBadRequest, "Add the client or their Instagram handle.")
		return
	}
	if in.Days == 0 {
		in.Days = 90
	}
	rec := coll.Rec{"client": clipStr(strings.TrimSpace(in.Client), 120), "handle": clipStr(h, 60), "notes": clipStr(in.Notes, 2000),
		"days": float64(in.Days), "status": "Waiting for data", "token": newToken(), "created": today(), "updated": time.Now().UTC().Format(time.RFC3339)}
	rec["title"] = auditName(rec) + " · " + time.Now().In(ist).Format("Jan 2006")
	out, err := s.Coll.Create(r.Context(), "audits", rec)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	s.seedPreview(out)
	writeJSON(w, http.StatusOK, map[string]any{"audit": out})
}

func (s *server) auditGet(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditByID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such audit.")
		return
	}
	out := map[string]any{"audit": rec}
	if s.Google != nil && s.Google.Configured() {
		if v, ok := s.loadView(r.Context(), rec); ok {
			out["view"] = v
		}
		if d, err := s.loadDataset(r.Context(), rec); err == nil {
			out["data"] = map[string]any{"posts": len(d.Posts), "ads": len(d.Ads), "sources": d.Sources, "notes": d.Notes, "account": d.Account, "pulled": d.Pulled}
		}
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) auditForWork(w http.ResponseWriter, r *http.Request) (coll.Rec, bool) {
	if !s.needGoogle(w) {
		return nil, false
	}
	rec, ok := s.auditByID(r.PathValue("id"))
	if !ok {
		writeErr(w, http.StatusNotFound, "No such audit.")
	}
	return rec, ok
}

func (s *server) auditPull(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditForWork(w, r)
	if !ok {
		return
	}
	var in struct {
		IG        string `json:"ig"`
		AdAccount string `json:"adAccount"`
		Days      int    `json:"days"`
	}
	if err := readJSON(w, r, &in, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, d, err := s.pullAudit(r.Context(), rec, in.IG, in.AdAccount, in.Days)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out, "posts": len(d.Posts), "ads": len(d.Ads), "notes": d.Notes})
}

func (s *server) pullAudit(ctx context.Context, rec coll.Rec, ig, act string, n int) (coll.Rec, audit.Dataset, error) {
	if !s.Meta.Configured() {
		return nil, audit.Dataset{}, errors.New("Meta isn't connected yet: set META_ACCESS_TOKEN on the server (see the setup guide in the README), or upload the client's exports instead")
	}
	if ig == "" {
		ig = str(rec["ig"])
	}
	if act == "" {
		act = str(rec["adAccount"])
	}
	if ig == "" && act == "" {
		return nil, audit.Dataset{}, errors.New("choose the client's Instagram account or ad account first")
	}
	if n == 0 {
		n = days(rec)
	}
	ctx, cancel := context.WithTimeout(ctx, 4*time.Minute)
	defer cancel()
	since := time.Now().AddDate(0, 0, -n)
	var nd audit.Dataset
	if ig == "" {
		// No Instagram account chosen: find the one the client's ads run as
		// (this also finds accounts that have no Facebook Page).
		if found, err := s.Meta.AdInstagramAccounts(ctx, act); err == nil && len(found) > 0 {
			ig = found[0].ID
			nd.Notes = append(nd.Notes, "Instagram account @"+found[0].Username+" was found through the ad account.")
		}
	}
	if ig != "" {
		d, err := s.Meta.Instagram(ctx, ig, since)
		if err != nil {
			return nil, nd, fmt.Errorf("Instagram: %w", err)
		}
		nd.Merge(d)
	}
	if act != "" {
		d, err := s.Meta.Ads(ctx, act, since, time.Now())
		if err != nil {
			return nil, nd, fmt.Errorf("ads: %w", err)
		}
		if ig != "" && len(d.Ads) > 0 {
			// The ad account may also run ads for other brands: keep only
			// ads that promote this account's own posts.
			if own, err := s.Meta.OwnMedia(ctx, ig); err == nil && len(own) > 0 {
				var dropped []string
				d.Ads, dropped = audit.KeepOwnAds(d.Ads, own)
				if len(dropped) > 0 {
					d.Excluded = dropped
					d.Notes = append(d.Notes, fmt.Sprintf("%d ad%s promoting other accounts' posts %s left out.", len(dropped), map[bool]string{true: "", false: "s"}[len(dropped) == 1], map[bool]string{true: "was", false: "were"}[len(dropped) == 1]))
				}
			}
		}
		nd.Merge(d)
	}
	return s.addData(ctx, rec, nd, map[string]any{"ig": ig, "adAccount": act, "days": float64(n)})
}

type uploadFile struct {
	Name string `json:"name"`
	Data string `json:"data"` // base64
}

func (s *server) parseUploads(files []uploadFile) (audit.Dataset, []string, error) {
	var nd audit.Dataset
	var got []string
	if len(files) == 0 {
		return nd, nil, errors.New("add at least one CSV file")
	}
	if len(files) > 6 {
		return nd, nil, errors.New("up to 6 files at a time")
	}
	for _, f := range files {
		b, err := base64.StdEncoding.DecodeString(f.Data[strings.IndexByte(f.Data, ',')+1:])
		if err != nil {
			return nd, nil, fmt.Errorf("%s couldn't be read", f.Name)
		}
		d, err := audit.ParseCSV(clipStr(f.Name, 120), b)
		if err != nil {
			return nd, nil, err
		}
		nd.Merge(d)
		got = append(got, fmt.Sprintf("%s: %d posts, %d ads", clipStr(f.Name, 80), len(d.Posts), len(d.Ads)))
	}
	return nd, got, nil
}

func (s *server) auditUpload(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditForWork(w, r)
	if !ok {
		return
	}
	var in struct {
		Files []uploadFile `json:"files"`
	}
	if err := readJSON(w, r, &in, 6*audit.MaxCSVBytes); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	nd, got, err := s.parseUploads(in.Files)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, d, err := s.addData(r.Context(), rec, nd, nil)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out, "files": got, "posts": len(d.Posts), "ads": len(d.Ads)})
}

func (s *server) auditAnalyze(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditForWork(w, r)
	if !ok {
		return
	}
	var in struct {
		Write bool   `json:"write"`
		Skill string `json:"skill"`
	}
	if err := readJSON(w, r, &in, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	out, v, err := s.analyzeAudit(r.Context(), rec, in.Write, in.Skill)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out, "view": v})
}

func (s *server) auditDeck(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditForWork(w, r)
	if !ok {
		return
	}
	link, out, err := s.makeAuditDeck(r.Context(), rec)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"audit": out, "link": link})
}

func fmtNum(v float64) string {
	if v < 0 {
		return "n/a"
	}
	switch {
	case v >= 1e7:
		return fmt.Sprintf("%.1f Cr", v/1e7)
	case v >= 1e5:
		return fmt.Sprintf("%.1f L", v/1e5)
	case v >= 1000:
		return fmt.Sprintf("%.1fk", v/1000)
	case v == float64(int64(v)):
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%.2f", v)
}

func pointsOf(ps []audit.Point) []string {
	var out []string
	for _, p := range ps {
		out = append(out, strings.TrimSpace(p.Title+" "+p.Detail))
	}
	return out
}

// adsResultLine is the deck's results line: sales when they are tracked,
// otherwise reach and clicks.
func adsResultLine(a *audit.AdsReport) string {
	if a.Purchases > 0 {
		return fmt.Sprintf("Purchases: %s, revenue %s %s, return on ad spend %.2fx", fmtNum(a.Purchases), a.Currency, fmtNum(a.Revenue), a.ROAS)
	}
	return fmt.Sprintf("Reach: %s people, %s impressions, %s clicks (no purchases tracked)", fmtNum(a.Reach), fmtNum(a.Impr), fmtNum(a.Clicks))
}

// makeAuditDeck builds a branded deck from the report and saves it to Drive.
func (s *server) makeAuditDeck(ctx context.Context, rec coll.Rec) (string, coll.Rec, error) {
	v, ok := s.loadView(ctx, rec)
	if !ok || v.Writeup == nil {
		return "", nil, errors.New("write the analysis first, then make the deck")
	}
	rp, wu := v.Report, v.Writeup
	sl := []pptx.Slide{{Title: wu.Headline, Points: []string{wu.Summary}}}
	if rp.Posts > 0 {
		snap := []string{fmt.Sprintf("Followers: %s", fmtNum(rp.Account.Followers)), fmt.Sprintf("Posts in the period: %d (%.1f a week)", rp.Posts, rp.PerWeek),
			fmt.Sprintf("Average reach: %s", fmtNum(rp.AvgReach)), fmt.Sprintf("Engagement rate: %.2f%%", rp.AvgER), fmt.Sprintf("Reels: %.0f%% of posts", rp.ReelShare)}
		if rp.BestDay != "" {
			snap = append(snap, "Best day: "+rp.BestDay+", best time: "+rp.BestHour+" (IST)")
		}
		sl = append(sl, pptx.Slide{Title: "The account at a glance", Points: snap})
		var tot []string
		for _, k := range totalKPIs(rp.Totals) {
			tot = append(tot, k.Label+": "+k.Val)
		}
		if len(tot) > 0 {
			sl = append(sl, pptx.Slide{Title: "The account, last 30 days (organic + ads)", Points: tot})
		}
	}
	add := func(t string, ps []string) {
		for len(ps) > 0 {
			n := min(5, len(ps))
			sl = append(sl, pptx.Slide{Title: t, Points: ps[:n]})
			ps, t = ps[n:], t+" (cont.)"
		}
	}
	add("What's working", pointsOf(wu.Working))
	add("What isn't", pointsOf(wu.NotWorking))
	var fm []string
	for _, f := range rp.Formats {
		fm = append(fm, fmt.Sprintf("%s: %d posts, average reach %s, engagement %.2f%%, %.1f saves and %.1f shares a post", f.Type, f.Count, fmtNum(f.AvgReach), f.AvgER, f.AvgSaves, f.AvgShares))
	}
	add("Formats compared", fm)
	add("Reels", pointsOf(wu.Reels))
	add("Hooks, captions and timing", pointsOf(wu.Content))
	if rp.Ads != nil {
		a := rp.Ads
		glance := []string{fmt.Sprintf("Spend: %s across %d ads", money(a.Currency, a.Spend), a.Ads), fmt.Sprintf("CTR %.2f%%, cost per click %s, CPM %s", a.CTR, money(a.Currency, a.CPC), money(a.Currency, a.CPM)), adsResultLine(a)}
		if a.Interactions > 0 {
			glance = append(glance, fmt.Sprintf("Interactions: %s (%s likes, %s comments, %s saves, %s shares) at %s each", fmtNum(a.Interactions), fmtNum(a.Likes), fmtNum(a.Comments), fmtNum(a.Saves), fmtNum(a.Shares), money(a.Currency, a.CPI)))
		}
		if a.Hidden > 0 {
			glance = append(glance, fmt.Sprintf("Only ads for this account are counted: %d for other accounts were left out", a.Hidden))
		}
		add("Ads at a glance", glance)
		add("Ads", pointsOf(wu.Ads))
	}
	var recs []string
	for _, x := range wu.Recommendations {
		recs = append(recs, fmt.Sprintf("[%s] %s: %s", x.Priority, x.Title, x.Detail))
	}
	add("Recommendations", recs)
	var plan []string
	for _, wk := range wu.Plan {
		plan = append(plan, wk.Label+": "+strings.Join(wk.Items, "; "))
	}
	add("Your next 30 days", plan)
	if len(sl) > pptx.MaxSlides {
		sl = sl[:pptx.MaxSlides]
	}
	client := str(rec["client"])
	sub := "Prepared by Aftermorphe"
	if client != "" {
		sub = "Prepared for " + client + " by Aftermorphe"
	}
	who := str(rec["client"])
	if h := auditHandle(rec, rp); h != "" {
		who = "@" + h
	}
	d := pptx.Deck{Title: strings.TrimSuffix("Instagram & ads audit: "+who, ": "), Label: "Audit", Subtitle: sub, Footer: "AFTERMORPHE", Date: time.Now().In(ist), Theme: pptx.ThemeNamed("aftermorphe"), Slides: sl}
	s.brandDeck(&d)
	b, err := pptx.Build(d)
	if err != nil {
		return "", nil, err
	}
	f, err := s.saveMedia(ctx, auditBrand(rec), "audits", pptx.FileName(d.Title), pptxMime, bytes.NewReader(b))
	if err != nil {
		return "", nil, fmt.Errorf("couldn't save the deck to Drive: %w", err)
	}
	out, err := s.saveAudit(ctx, rec, map[string]any{"deck": f.Link})
	return f.Link, out, err
}

// ---- the client's page: /a/{token} ----

func (s *server) auditPublic(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditByToken(r.PathValue("token"))
	if !ok {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.WriteHeader(http.StatusNotFound)
		_ = auditTmpl.ExecuteTemplate(w, "missing", nil)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Robots-Tag", "noindex, nofollow")
	st := str(rec["status"])
	if (st == "Ready" || st == "Shared") && s.Google != nil && s.Google.Configured() {
		if v, ok := s.loadView(r.Context(), rec); ok && v.Writeup != nil {
			if s.Meta.Configured() {
				// Post pictures through Studio, so they don't expire.
				v.Report.Top = proxiedThumbs(v.Report.Top, r.PathValue("token"))
				v.Report.Bottom = proxiedThumbs(v.Report.Bottom, r.PathValue("token"))
			}
			_ = auditTmpl.ExecuteTemplate(w, "report", reportPage(rec, v))
			return
		}
	}
	business := ""
	if s.Meta != nil {
		business = s.Meta.Business
	}
	data := map[string]any{"Name": auditName(rec), "Client": str(rec["client"]), "Handle": strings.TrimPrefix(str(rec["handle"]), "@"),
		"Token": r.PathValue("token"), "Status": st, "Business": business, "Sources": str(rec["sources"]),
		"CanRequest": s.Meta.Configured() && business != "", "AdAccount": strings.TrimPrefix(str(rec["adAccount"]), "act_")}
	if p := s.preview(r.Context(), str(rec["handle"])); p != nil && p.Err == "" {
		data["Preview"] = p
	}
	_ = auditTmpl.ExecuteTemplate(w, "intake", data)
}

// proxiedThumbs points the pictures of posts read from the Instagram API
// (numeric ids) at /a/{token}/thumb/{id}. It copies the slice: the report is
// shared through the cache.
func proxiedThumbs(cards []audit.PostCard, token string) []audit.PostCard {
	out := make([]audit.PostCard, len(cards))
	for i, c := range cards {
		if isDigits(c.ID) {
			c.Thumb = "/a/" + url.PathEscape(token) + "/thumb/" + c.ID
		}
		out[i] = c
	}
	return out
}

func isDigits(s string) bool {
	if s == "" || len(s) > 30 {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

type igThumbEntry struct {
	url string
	at  time.Time
}

var (
	igThumbMu sync.Mutex
	igThumbs  = map[string]igThumbEntry{}
)

// auditThumb redirects to a fresh picture link for one of the report's posts.
// Only posts in the report are served, so this can't be used to look up
// anything else through Studio's Meta token.
func (s *server) auditThumb(w http.ResponseWriter, r *http.Request) {
	rec, ok := s.auditByToken(r.PathValue("token"))
	id := r.PathValue("id")
	if !ok || !isDigits(id) || !s.Meta.Configured() {
		http.NotFound(w, r)
		return
	}
	v, ok := s.loadView(r.Context(), rec)
	if !ok {
		http.NotFound(w, r)
		return
	}
	saved := ""
	found := false
	for _, c := range append(append([]audit.PostCard{}, v.Report.Top...), v.Report.Bottom...) {
		if c.ID == id {
			found, saved = true, c.Thumb
		}
	}
	if !found {
		http.NotFound(w, r)
		return
	}
	igThumbMu.Lock()
	e, hit := igThumbs[id]
	igThumbMu.Unlock()
	if !hit || time.Since(e.at) > 6*time.Hour {
		if u, err := s.Meta.MediaThumb(r.Context(), id); err == nil && u != "" {
			e = igThumbEntry{u, time.Now()}
			igThumbMu.Lock()
			if len(igThumbs) > 5000 {
				igThumbs = map[string]igThumbEntry{}
			}
			igThumbs[id] = e
			igThumbMu.Unlock()
		} else if e.url == "" {
			e.url = saved
		}
	}
	if !strings.HasPrefix(e.url, "https://") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.Redirect(w, r, e.url, http.StatusFound)
}

func (s *server) auditPublicUpload(w http.ResponseWriter, r *http.Request) {
	if !s.auditLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many uploads. Wait a minute and try again.")
		return
	}
	rec, ok := s.auditByToken(r.PathValue("token"))
	if !ok {
		writeErr(w, http.StatusNotFound, "This audit link isn't valid.")
		return
	}
	if s.Google == nil || !s.Google.Configured() {
		writeErr(w, http.StatusServiceUnavailable, "Uploads aren't available right now. Please email the files to Aftermorphe.")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, 6*audit.MaxCSVBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil { // #nosec G120 -- body capped by MaxBytesReader on the line above
		writeErr(w, http.StatusBadRequest, "The files were too large or couldn't be read.")
		return
	}
	var files []uploadFile
	for _, fh := range r.MultipartForm.File["files"] {
		f, err := fh.Open()
		if err != nil {
			continue
		}
		b, _ := io.ReadAll(io.LimitReader(f, audit.MaxCSVBytes+1))
		_ = f.Close()
		files = append(files, uploadFile{Name: fh.Filename, Data: base64.StdEncoding.EncodeToString(b)})
	}
	nd, got, err := s.parseUploads(files)
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	nd.Notes = append(nd.Notes, "Uploaded by the client on "+time.Now().In(ist).Format("2 Jan 2006"))
	if _, _, err := s.addData(r.Context(), rec, nd, nil); err != nil {
		s.Log.Warn("audit upload", "err", err)
		writeErr(w, http.StatusBadGateway, "The files were read but couldn't be saved. Please try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "files": got})
}

func (s *server) auditPublicShared(w http.ResponseWriter, r *http.Request) {
	if !s.auditLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Please wait a minute.")
		return
	}
	rec, ok := s.auditByToken(r.PathValue("token"))
	if !ok {
		writeErr(w, http.StatusNotFound, "This audit link isn't valid.")
		return
	}
	var in struct {
		Note string `json:"note"`
	}
	_ = readJSON(w, r, &in, 4<<10) // the note is optional: a missing or bad body just means no note
	ch := map[string]any{}
	if st := str(rec["status"]); st == "" || st == "Waiting for data" || st == "Access requested" {
		ch["status"] = "Access given"
	}
	note := "Client says access was shared on " + time.Now().In(ist).Format("2 Jan 2006 15:04")
	if n := strings.TrimSpace(in.Note); n != "" {
		note += ": " + clipStr(n, 500)
	}
	ch["notes"] = clipStr(strings.TrimSpace(str(rec["notes"])+"\n"+note), 2000)
	if _, err := s.saveAudit(r.Context(), rec, ch); err != nil {
		writeErr(w, http.StatusBadGateway, "Couldn't save that. Please try again.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// auditLink is the client's page for an audit.
func (s *server) auditLink(rec coll.Rec) string {
	return s.PublicURL + "/a/" + str(rec["token"]) // a path only when PUBLIC_URL isn't set
}

// findAudit finds an audit by id, client name or Instagram handle (newest first).
func (s *server) findAudit(q string) (coll.Rec, error) {
	q = strings.TrimSpace(strings.TrimPrefix(q, "@"))
	if q == "" {
		return nil, errors.New("say which audit: its id, client or Instagram handle")
	}
	if rec, ok := s.auditByID(q); ok {
		return rec, nil
	}
	list, err := s.Coll.List("audits")
	if err != nil {
		return nil, err
	}
	for _, r := range list {
		if strings.EqualFold(str(r["client"]), q) || strings.EqualFold(strings.TrimPrefix(str(r["handle"]), "@"), q) {
			return r, nil
		}
	}
	return nil, fmt.Errorf("no audit for %q; create one with create_audit", q)
}

func (s *server) auditSummary(rec coll.Rec) map[string]any {
	return map[string]any{"id": rec["_id"], "client": rec["client"], "instagram": rec["handle"], "status": rec["status"], "link": s.auditLink(rec),
		"data_sources": rec["sources"], "deck": rec["deck"], "headline": rec["headline"]}
}

func (s *server) toolCreateAudit(ctx context.Context, a map[string]any) (any, error) {
	h := strings.TrimPrefix(arg(a, "instagram"), "@")
	if arg(a, "client") == "" && h == "" {
		return nil, errors.New("give the client or their Instagram handle")
	}
	n := argInt(a, "days")
	if n == 0 {
		n = 90
	}
	rec := coll.Rec{"client": clipStr(arg(a, "client"), 120), "handle": clipStr(h, 60), "notes": clipStr(arg(a, "notes"), 2000), "days": float64(n),
		"status": "Waiting for data", "token": newToken(), "created": today(), "updated": time.Now().UTC().Format(time.RFC3339)}
	rec["title"] = auditName(rec) + " · " + time.Now().In(ist).Format("Jan 2006")
	out, err := s.Coll.Create(ctx, "audits", rec)
	if err != nil {
		return nil, err
	}
	s.seedPreview(out)
	res := s.auditSummary(out)
	res["next"] = "Send the link to the client. It shows their public Instagram snapshot straight away; they request read-only access for their ad account with one click, share Instagram as a partner (or upload CSV exports), and Studio pulls the data by itself once access is in."
	return res, nil
}

func (s *server) toolRunAudit(ctx context.Context, a map[string]any) (any, error) {
	if !s.Google.Configured() {
		return nil, errors.New("Google isn't connected in Studio; audits are stored in the Drive folder")
	}
	rec, err := s.findAudit(arg(a, "audit"))
	if err != nil {
		return nil, err
	}
	res := map[string]any{}
	if argBool(a, "pull") || arg(a, "instagram_account_id") != "" || arg(a, "ad_account") != "" {
		out, d, err := s.pullAudit(ctx, rec, arg(a, "instagram_account_id"), arg(a, "ad_account"), argInt(a, "days"))
		if err != nil {
			return nil, err
		}
		rec = out
		res["pulled"] = map[string]any{"posts": len(d.Posts), "ads": len(d.Ads), "notes": d.Notes}
	}
	out, v, err := s.analyzeAudit(ctx, rec, argBool(a, "write"), arg(a, "skill"))
	if err != nil {
		return nil, err
	}
	res["audit"] = s.auditSummary(out)
	res["report"] = v.Report
	if v.Writeup != nil {
		res["analysis"] = v.Writeup.Markdown()
	} else {
		_, _, skill := s.auditSkill(ctx, arg(a, "skill"))
		res["next"] = "Write the analysis from this report (use only its numbers), following the audit playbook below, then call save_audit_analysis. Or call run_audit with write: true to let Studio's AI write it."
		res["playbook"] = skill
	}
	return res, nil
}

func (s *server) toolAuditData(ctx context.Context, a map[string]any) (any, error) {
	rec, err := s.findAudit(arg(a, "audit"))
	if err != nil {
		return nil, err
	}
	res := s.auditSummary(rec)
	if s.Google.Configured() {
		if v, ok := s.loadView(ctx, rec); ok {
			res["report"] = v.Report
			if v.Writeup != nil {
				res["analysis"] = v.Writeup.Markdown()
			}
		} else if d, err := s.loadDataset(ctx, rec); err == nil {
			res["data"] = map[string]any{"posts": len(d.Posts), "ads": len(d.Ads), "sources": d.Sources}
			res["next"] = "Call run_audit to work out the report."
		}
	}
	return res, nil
}

func (s *server) toolSaveAuditAnalysis(ctx context.Context, a map[string]any) (any, error) {
	rec, err := s.findAudit(arg(a, "audit"))
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(a["analysis"])
	if err != nil || len(raw) < 10 {
		return nil, errors.New("give the analysis as an object with headline, summary, working, notWorking, reels, content, ads, recommendations and plan")
	}
	wu, err := audit.ParseWriteup(string(raw))
	if err != nil {
		return nil, err
	}
	v, ok := s.loadView(ctx, rec)
	if !ok {
		return nil, errors.New("there's no report yet: call run_audit first")
	}
	wu.Model = "Claude (via the Studio connector)"
	if _, name, _ := s.auditSkill(ctx, arg(a, "skill")); name != "" {
		wu.Skill = name
	}
	v.Writeup = &wu
	fid, err := s.storeJSON(ctx, auditBrand(rec), fmt.Sprintf("Audit report – %s – %s.json", auditName(rec), time.Now().In(ist).Format("2006-01-02 1504")), v)
	if err != nil {
		return nil, err
	}
	s.auditCache.put(fid, v)
	ch := map[string]any{"reportFile": fid, "writeup": clipStr(wu.Markdown(), 32000), "headline": clipStr(wu.Headline, 500)}
	if str(rec["status"]) != "Shared" {
		ch["status"] = "Ready"
	}
	out, err := s.saveAudit(ctx, rec, ch)
	if err != nil {
		return nil, err
	}
	res := s.auditSummary(out)
	res["next"] = "The client's page now shows the report. Use make_audit_deck for a Drive deck."
	return res, nil
}

func (s *server) toolAuditDeck(ctx context.Context, a map[string]any) (any, error) {
	if !s.Google.Configured() {
		return nil, errors.New("Google isn't connected in Studio")
	}
	rec, err := s.findAudit(arg(a, "audit"))
	if err != nil {
		return nil, err
	}
	link, out, err := s.makeAuditDeck(ctx, rec)
	if err != nil {
		return nil, err
	}
	res := s.auditSummary(out)
	res["deck"] = link
	return res, nil
}
