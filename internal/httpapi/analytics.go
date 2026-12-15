package httpapi

// The Analytics page: Aftermorphe's own marketing numbers in one place —
// Instagram, Instagram/Meta ads, the website and leads — with a summary on
// top and the change against the period before.

import (
	"context"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
)

type anEntry struct {
	at  time.Time
	val map[string]any
}

func pos(v float64) float64 {
	if v < 0 {
		return 0
	}
	return v
}

func ratio(a, b float64) float64 {
	if b <= 0 {
		return 0
	}
	return a / b
}

type kv struct {
	Name  string  `json:"name"`
	Value float64 `json:"value"`
}

func topKV(m map[string]float64, n int) []kv {
	out := make([]kv, 0, len(m))
	for k, v := range m {
		out = append(out, kv{k, v})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Value != out[j].Value {
			return out[i].Value > out[j].Value
		}
		return out[i].Name < out[j].Name
	})
	if n > 0 && len(out) > n {
		out = out[:n]
	}
	return out
}

func (s *server) analyticsGet(w http.ResponseWriter, r *http.Request) {
	days, _ := strconv.Atoi(r.URL.Query().Get("days"))
	switch days {
	case 7, 14, 30, 90:
	default:
		days = 30
	}
	act := strings.ReplaceAll(strings.TrimSpace(r.URL.Query().Get("act")), " ", "")
	if act != "" {
		if !adAcctRe.MatchString(act) {
			writeErr(w, http.StatusBadRequest, "That isn't an ad account ID.")
			return
		}
		if !strings.HasPrefix(act, "act_") {
			act = "act_" + act
		}
	}
	ig := strings.TrimSpace(r.URL.Query().Get("ig"))
	if ig != "" && ig != "all" && ig != "none" && !igIDRe.MatchString(ig) {
		writeErr(w, http.StatusBadRequest, "That isn't an Instagram account ID.")
		return
	}
	key := strconv.Itoa(days) + "|" + act + "|" + ig
	if r.URL.Query().Get("fresh") != "1" {
		if v, ok := s.anCache.Load(key); ok {
			if e := v.(anEntry); time.Since(e.at) < 10*time.Minute {
				c := make(map[string]any, len(e.val)+1)
				for k, v := range e.val {
					c[k] = v
				}
				c["cachedAt"] = e.at
				writeJSON(w, http.StatusOK, c)
				return
			}
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()
	out := s.analytics(ctx, days, act, ig)
	s.anCache.Store(key, anEntry{time.Now(), out})
	writeJSON(w, http.StatusOK, out)
}

func (s *server) analytics(ctx context.Context, days int, act, ig string) map[string]any {
	now := time.Now().In(ist)
	today, _ := time.ParseInLocation("2006-01-02", now.Format("2006-01-02"), ist)
	from := today.AddDate(0, 0, -(days - 1))
	prevFrom, prevTo := from.AddDate(0, 0, -days), from.AddDate(0, 0, -1)
	d := func(t time.Time) string { return t.Format("2006-01-02") }
	var dayList []string
	for t := from; !t.After(today); t = t.AddDate(0, 0, 1) {
		dayList = append(dayList, d(t))
	}
	out := map[string]any{"days": days, "from": d(from), "to": d(today), "prevFrom": d(prevFrom), "prevTo": d(prevTo), "dayList": dayList}
	var mu sync.Mutex
	set := func(k string, v any) { mu.Lock(); out[k] = v; mu.Unlock() }
	var wg sync.WaitGroup
	run := func(f func()) { wg.Add(1); go func() { defer wg.Done(); f() }() }

	run(func() { set("instagram", s.anInstagram(ctx, from, today, prevFrom, prevTo, days)) })
	run(func() { set("ads", s.anAds(ctx, act, ig, from, today, prevFrom, prevTo)) })
	run(func() { set("website", s.anWebsite(ctx, from, today, prevFrom, prevTo, dayList)) })
	run(func() { set("leads", s.anLeads(from, today, prevFrom, prevTo, dayList)) })
	run(func() {
		rates, _, _ := s.fx.Table(ctx, today, today)
		set("usdInr", rates[d(today)])
	})
	wg.Wait()
	out["summary"] = anSummary(out)
	return out
}

// ---- Instagram ----

type fmtStat struct {
	Format       string  `json:"format"`
	Posts        int     `json:"posts"`
	Reach        float64 `json:"avgReach"`
	Views        float64 `json:"avgViews"`
	Interactions float64 `json:"avgInteractions"`
	ER           float64 `json:"engagementRate"` // interactions / reach
	Saves        float64 `json:"avgSaves"`
	Shares       float64 `json:"avgShares"`
}

func interactions(p audit.Post) float64 {
	return pos(p.Likes) + pos(p.Comments) + pos(p.Saves) + pos(p.Shares)
}

func (s *server) anInstagram(ctx context.Context, from, to, prevFrom, prevTo time.Time, days int) map[string]any {
	account := s.Keys.Get("meta", "account")
	res := map[string]any{"configured": s.Meta.Configured() && account != ""}
	if res["configured"] == false {
		res["note"] = "Connect Meta in Integrations (token and Instagram account ID) to see Instagram numbers."
		return res
	}
	var errs []string
	ds, err := s.Meta.Instagram(ctx, account, prevFrom)
	if err != nil {
		res["error"] = err.Error()
		return res
	}
	res["account"] = ds.Account
	end := to.AddDate(0, 0, 1)
	var cur, prev []audit.Post
	for _, p := range ds.Posts {
		t := p.Time.In(ist)
		switch {
		case !t.Before(from) && t.Before(end):
			cur = append(cur, p)
		case !t.Before(prevFrom) && t.Before(from):
			prev = append(prev, p)
		}
	}
	sum := func(ps []audit.Post) map[string]float64 {
		m := map[string]float64{"posts": float64(len(ps))}
		for _, p := range ps {
			m["reach"] += pos(p.Reach)
			m["views"] += pos(p.Views)
			m["likes"] += pos(p.Likes)
			m["comments"] += pos(p.Comments)
			m["saves"] += pos(p.Saves)
			m["shares"] += pos(p.Shares)
			m["follows"] += pos(p.Follows)
			m["interactions"] += interactions(p)
		}
		m["engagementRate"] = ratio(m["interactions"], m["reach"])
		m["avgReach"] = ratio(m["reach"], m["posts"])
		m["avgInteractions"] = ratio(m["interactions"], m["posts"])
		return m
	}
	res["posts"] = sum(cur)
	res["prevPosts"] = sum(prev)
	// By format.
	byF := map[string]*fmtStat{}
	for _, p := range cur {
		f := p.Type
		if f == "" {
			f = "IMAGE"
		}
		if byF[f] == nil {
			byF[f] = &fmtStat{Format: f}
		}
		x := byF[f]
		x.Posts++
		x.Reach += pos(p.Reach)
		x.Views += pos(p.Views)
		x.Interactions += interactions(p)
		x.Saves += pos(p.Saves)
		x.Shares += pos(p.Shares)
	}
	var formats []fmtStat
	for _, x := range byF {
		n := float64(x.Posts)
		x.ER = ratio(x.Interactions, x.Reach)
		x.Reach, x.Views, x.Interactions, x.Saves, x.Shares = x.Reach/n, x.Views/n, x.Interactions/n, x.Saves/n, x.Shares/n
		formats = append(formats, *x)
	}
	sort.Slice(formats, func(i, j int) bool { return formats[i].Posts > formats[j].Posts })
	res["formats"] = formats
	// Top posts by interactions.
	top := append([]audit.Post(nil), cur...)
	sort.Slice(top, func(i, j int) bool { return interactions(top[i]) > interactions(top[j]) })
	if len(top) > 60 {
		top = top[:60]
	}
	var tops []map[string]any
	for _, p := range top {
		tops = append(tops, map[string]any{"id": p.ID, "type": p.Type, "caption": clipStr(p.Caption, 140), "permalink": p.Permalink, "thumb": p.Thumb,
			"time": p.Time, "reach": p.Reach, "views": p.Views, "likes": p.Likes, "comments": p.Comments, "saves": p.Saves, "shares": p.Shares,
			"interactions": interactions(p), "er": ratio(interactions(p), pos(p.Reach))})
	}
	res["top"] = tops
	// When posts do best: average reach by weekday.
	wd := map[string][2]float64{}
	for _, p := range cur {
		k := p.Time.In(ist).Weekday().String()[:3]
		v := wd[k]
		wd[k] = [2]float64{v[0] + pos(p.Reach), v[1] + 1}
	}
	var week []map[string]any
	for _, k := range []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"} {
		v := wd[k]
		week = append(week, map[string]any{"day": k, "posts": v[1], "avgReach": ratio(v[0], v[1])})
	}
	res["weekdays"] = week
	// Account-level insights (Meta keeps 30 days).
	if tot, err := s.Meta.AccountTotals(ctx, account, from, to.AddDate(0, 0, 1)); err == nil {
		res["account30"] = tot
		if days > 30 {
			res["accountNote"] = "Account totals cover the last 30 days (Meta's limit)."
		}
	} else {
		errs = append(errs, "account insights: "+err.Error())
	}
	if days <= 30 {
		if tot, err := s.Meta.AccountTotals(ctx, account, prevFrom, from); err == nil {
			res["prevAccount"] = tot
		}
	}
	if daily, err := s.Meta.AccountDaily(ctx, account, min(days, 30)); err == nil {
		res["daily"] = daily
	} else {
		errs = append(errs, "daily insights: "+err.Error())
	}
	if len(errs) > 0 {
		res["errors"] = errs
	}
	return res
}

// ---- Ads ----

func adSums(ds audit.Dataset) map[string]float64 {
	m := map[string]float64{}
	for _, a := range ds.Ads {
		m["spend"] += a.Spend
		m["impressions"] += a.Impr
		m["reach"] += a.Reach
		m["clicks"] += a.Clicks
		m["results"] += a.Results
		m["purchases"] += a.Purchases
		m["revenue"] += a.Revenue
	}
	m["ads"] = float64(len(ds.Ads))
	m["ctr"] = ratio(m["clicks"], m["impressions"])
	m["cpc"] = ratio(m["spend"], m["clicks"])
	m["cpm"] = ratio(m["spend"], m["impressions"]) * 1000
	m["frequency"] = ratio(m["impressions"], m["reach"])
	m["costPerResult"] = ratio(m["spend"], m["results"])
	m["roas"] = ratio(m["revenue"], m["spend"])
	return m
}

func (s *server) anAds(ctx context.Context, act, ig string, from, to, prevFrom, prevTo time.Time) map[string]any {
	def := s.Keys.Get("meta", "adAccount")
	if def != "" && !strings.HasPrefix(def, "act_") {
		def = "act_" + def
	}
	if act == "" {
		act = def
	}
	res := map[string]any{"configured": s.Meta.Configured() && act != "", "account": act, "default": def}
	if res["configured"] == false {
		res["note"] = "Add Aftermorphe's own ad account ID in Integrations → Meta (and share the ad account with the Studio system user) to see ad results."
		return res
	}
	var cur, prev audit.Dataset
	var curErr, prevErr error
	var wg sync.WaitGroup
	wg.Add(2)
	go func() { defer wg.Done(); cur, curErr = s.Meta.Ads(ctx, act, from, to) }()
	go func() { defer wg.Done(); prev, prevErr = s.Meta.Ads(ctx, act, prevFrom, prevTo) }()
	wg.Wait()
	if curErr != nil {
		res["error"] = curErr.Error()
		return res
	}
	res["currency"] = cur.Currency
	// Split by the Instagram account each ad runs as: one ad account can
	// carry ads for several brands.
	own := s.Keys.Get("meta", "account")
	accts := s.adIGAccounts(ctx, cur)
	if own != "" {
		found := false
		for _, a := range accts {
			if a["id"] == own {
				found = true
			}
		}
		if !found { // listed even with no ads, so it can be the default
			name := ""
			if v, ok := s.igNames.Load(own); ok {
				name = v.(string)
			} else if u, err := s.Meta.Username(ctx, own); err == nil && u != "" {
				name = "@" + u
				s.igNames.Store(own, name)
			}
			accts = append([]map[string]any{{"id": own, "name": name, "spend": 0.0, "ads": 0}}, accts...)
		}
		res["own"] = own
	}
	res["igAccounts"] = accts
	pick := ig
	if pick == "" { // default: only Studio's own Instagram account (@aftermorphe)
		pick = "all"
		if own != "" {
			pick = own
		}
	}
	res["ig"] = pick
	if pick != "all" {
		cur, prev = byIG(cur, pick), byIG(prev, pick)
	}
	res["totals"] = adSums(cur)
	if prevErr == nil {
		res["prev"] = adSums(prev)
	}
	// Result type: the most common one across ads.
	rt := map[string]float64{}
	for _, a := range cur.Ads {
		if a.ResultType != "" {
			rt[a.ResultType] += a.Spend + 1
		}
	}
	if t := topKV(rt, 1); len(t) > 0 {
		res["resultType"] = t[0].Name
	}
	daily := map[string]float64{}
	dImpr := map[string]float64{}
	for _, x := range cur.AdDaily {
		daily[x.Day] += x.Spend
		dImpr[x.Day] += x.Impr
	}
	var dl []map[string]any
	for t := from; !t.After(to); t = t.AddDate(0, 0, 1) {
		k := t.Format("2006-01-02")
		dl = append(dl, map[string]any{"day": k, "spend": daily[k], "impressions": dImpr[k]})
	}
	res["daily"] = dl
	camp := map[string]*map[string]float64{}
	for _, a := range cur.Ads {
		k := a.Campaign
		if k == "" {
			k = "(no campaign)"
		}
		if camp[k] == nil {
			camp[k] = &map[string]float64{}
		}
		m := *camp[k]
		m["spend"] += a.Spend
		m["impressions"] += a.Impr
		m["clicks"] += a.Clicks
		m["results"] += a.Results
		m["revenue"] += a.Revenue
	}
	var cl []map[string]any
	for k, mp := range camp {
		m := *mp
		cl = append(cl, map[string]any{"name": k, "spend": m["spend"], "impressions": m["impressions"], "clicks": m["clicks"], "results": m["results"],
			"ctr": ratio(m["clicks"], m["impressions"]), "costPerResult": ratio(m["spend"], m["results"]), "roas": ratio(m["revenue"], m["spend"])})
	}
	sort.Slice(cl, func(i, j int) bool { return cl[i]["spend"].(float64) > cl[j]["spend"].(float64) })
	res["campaigns"] = cl
	ads := append([]audit.AdRow(nil), cur.Ads...)
	sort.Slice(ads, func(i, j int) bool { return ads[i].Spend > ads[j].Spend })
	if len(ads) > 8 {
		ads = ads[:8]
	}
	var al []map[string]any
	for _, a := range ads {
		al = append(al, map[string]any{"name": a.Name, "campaign": a.Campaign, "thumb": a.Thumb, "permalink": a.Permalink, "spend": a.Spend, "impressions": a.Impr,
			"clicks": a.Clicks, "ctr": ratio(a.Clicks, a.Impr), "results": a.Results, "resultType": a.ResultType, "costPerResult": ratio(a.Spend, a.Results)})
	}
	res["topAds"] = al
	if len(cur.Notes) > 0 {
		res["notes"] = cur.Notes
	}
	return res
}

// ---- Website ----

func (s *server) anWebsite(ctx context.Context, from, to, prevFrom, prevTo time.Time, dayList []string) map[string]any {
	f := func(t time.Time) string { return t.Format("2006-01-02") }
	cur, err := s.webDays(ctx, f(from), f(to))
	res := map[string]any{"configured": true}
	if err != nil {
		res["error"] = err.Error()
	}
	prev, _ := s.webDays(ctx, f(prevFrom), f(prevTo))
	agg := func(m map[string]*webDay) *webDay {
		t := &webDay{}
		for _, d := range m {
			t.add(d)
		}
		return t
	}
	sums := func(t *webDay) map[string]float64 {
		return map[string]float64{"views": t.Views, "visitors": t.Visitors, "newVisitors": t.New, "returning": pos(t.Visitors - t.New), "sessions": t.Sessions,
			"viewsPerSession": ratio(t.Views, t.Sessions), "bounceRate": ratio(pos(t.Sessions-t.Multi), t.Sessions), "avgTimeSec": ratio(t.TimeSec, t.TimeN)}
	}
	ct, pt := agg(cur), agg(prev)
	res["totals"] = sums(ct)
	res["prev"] = sums(pt)
	var dl []map[string]any
	for _, k := range dayList {
		x := cur[k]
		if x == nil {
			x = &webDay{}
		}
		dl = append(dl, map[string]any{"day": k, "views": x.Views, "visitors": x.Visitors, "sessions": x.Sessions})
	}
	res["daily"] = dl
	res["pages"] = topKV(ct.Pages, 12)
	res["sources"] = topKV(ct.Sources, 12)
	res["devices"] = topKV(ct.Devices, 0)
	res["campaigns"] = topKV(ct.Campaigns, 10)
	hours := make([]float64, 24)
	for h, v := range ct.Hours {
		if i, err := strconv.Atoi(h); err == nil && i >= 0 && i < 24 {
			hours[i] = v
		}
	}
	res["hours"] = hours
	res["tracking"] = "First-party, cookie-free counter on aftermorphe's own site (no Google Analytics). Studio staff are not counted."
	return res
}

// ---- Leads ----

func (s *server) anLeads(from, to, prevFrom, prevTo time.Time, dayList []string) map[string]any {
	res := map[string]any{}
	if s.Store == nil {
		return res
	}
	list, err := s.Store.List()
	if err != nil {
		res["error"] = err.Error()
		return res
	}
	end := to.AddDate(0, 0, 1)
	cnt, prevCnt, web, won, prevWeb := 0, 0, 0, 0, 0
	src := map[string]float64{}
	daily := map[string]float64{}
	stage := map[string]float64{}
	for _, l := range list {
		t := l.CreatedAt.In(ist)
		isWeb := l.Source == "Website form"
		switch {
		case !t.Before(from) && t.Before(end):
			cnt++
			s := l.Source
			if s == "" {
				s = "Other"
			}
			src[s]++
			daily[t.Format("2006-01-02")]++
			stage[l.Stage]++
			if isWeb {
				web++
			}
		case !t.Before(prevFrom) && t.Before(from):
			prevCnt++
			if isWeb {
				prevWeb++
			}
		}
		if !l.WonAt.IsZero() && !l.WonAt.In(ist).Before(from) && l.WonAt.In(ist).Before(end) {
			won++
		}
	}
	var dl []map[string]any
	for _, k := range dayList {
		dl = append(dl, map[string]any{"day": k, "leads": daily[k]})
	}
	res["total"], res["prev"], res["website"], res["prevWebsite"], res["won"] = cnt, prevCnt, web, prevWeb, won
	res["sources"] = topKV(src, 10)
	res["stages"] = topKV(stage, 0)
	res["daily"] = dl
	return res
}

// ---- Summary ----

func f64(m map[string]any, path ...string) float64 {
	var cur any = m
	for _, p := range path {
		switch c := cur.(type) {
		case map[string]any:
			cur = c[p]
		case map[string]float64:
			cur = c[p]
		default:
			return 0
		}
	}
	switch v := cur.(type) {
	case float64:
		return v
	case int:
		return float64(v)
	}
	return 0
}

func anSummary(out map[string]any) map[string]any {
	ig, _ := out["instagram"].(map[string]any)
	ad, _ := out["ads"].(map[string]any)
	web, _ := out["website"].(map[string]any)
	ld, _ := out["leads"].(map[string]any)
	rate, _ := out["usdInr"].(float64)
	spend, prevSpend := f64(ad, "totals", "spend"), f64(ad, "prev", "spend")
	cur := ""
	if ad != nil {
		cur, _ = ad["currency"].(string)
	}
	spendINR, prevINR := spend, prevSpend
	if strings.EqualFold(cur, "USD") && rate > 0 {
		spendINR, prevINR = spend*rate, prevSpend*rate
	}
	leads, prevLeads := f64(ld, "total"), f64(ld, "prev")
	visitors, prevVisitors := f64(web, "totals", "visitors"), f64(web, "prev", "visitors")
	reach := f64(ig, "account30", "reach")
	if reach == 0 {
		reach = f64(ig, "posts", "reach")
	}
	s := map[string]any{
		"followers":          f64(ig, "account", "followers"),
		"igReach":            reach,
		"prevIgReach":        f64(ig, "prevAccount", "reach"),
		"igInteractions":     f64(ig, "posts", "interactions"),
		"prevIgInteractions": f64(ig, "prevPosts", "interactions"),
		"igEngagement":       f64(ig, "posts", "engagementRate"),
		"newFollowers":       f64(ig, "account30", "follows_and_unfollows"),
		"profileViews":       f64(ig, "account30", "profile_views"),
		"websiteClicks":      f64(ig, "account30", "website_clicks"),
		"posts":              f64(ig, "posts", "posts"),
		"prevPosts":          f64(ig, "prevPosts", "posts"),
		"adSpendInr":         spendINR,
		"prevAdSpendInr":     prevINR,
		"adImpressions":      f64(ad, "totals", "impressions"),
		"adClicks":           f64(ad, "totals", "clicks"),
		"adResults":          f64(ad, "totals", "results"),
		"leads":              leads,
		"prevLeads":          prevLeads,
		"won":                f64(ld, "won"),
		"costPerLeadInr":     ratio(spendINR, leads),
		"prevCostPerLeadInr": ratio(prevINR, prevLeads),
		"visitors":           visitors,
		"prevVisitors":       prevVisitors,
		"views":              f64(web, "totals", "views"),
		"conversion":         ratio(f64(ld, "website"), visitors),
		"prevConversion":     ratio(f64(ld, "prevWebsite"), prevVisitors),
	}
	return s
}

// analyticsAdAccounts lists the ad accounts Studio can read, for the ad
// account picker on the Instagram ads tab.
func (s *server) analyticsAdAccounts(w http.ResponseWriter, r *http.Request) {
	def := s.Keys.Get("meta", "adAccount")
	if def != "" && !strings.HasPrefix(def, "act_") {
		def = "act_" + def
	}
	out := map[string]any{"default": def, "accounts": []any{}}
	if !s.Meta.Configured() {
		writeJSON(w, http.StatusOK, out)
		return
	}
	if v, ok := s.anCache.Load("adaccounts"); ok {
		if e := v.(anEntry); time.Since(e.at) < 10*time.Minute && r.URL.Query().Get("fresh") != "1" {
			writeJSON(w, http.StatusOK, map[string]any{"default": def, "accounts": e.val["accounts"]})
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	_, ads, err := s.Meta.Assets(ctx)
	var list []map[string]any
	for _, a := range ads {
		if a.Ready {
			list = append(list, map[string]any{"id": a.ID, "name": a.Name, "currency": a.Currency})
		}
	}
	sort.Slice(list, func(i, j int) bool {
		return strings.ToLower(list[i]["name"].(string)) < strings.ToLower(list[j]["name"].(string))
	})
	out["accounts"] = list
	if err != nil {
		out["error"] = err.Error()
	} else {
		s.anCache.Store("adaccounts", anEntry{time.Now(), out})
	}
	writeJSON(w, http.StatusOK, out)
}

// igThumbGet sends a fresh picture link for one of the account's Instagram
// posts. Instagram's links expire, so pictures that fail to load ask here.
func (s *server) igThumbGet(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if !igIDRe.MatchString(id) {
		http.NotFound(w, r)
		return
	}
	igThumbMu.Lock()
	e, hit := igThumbs[id]
	igThumbMu.Unlock()
	if !hit || time.Since(e.at) > 6*time.Hour {
		u, err := s.Meta.MediaThumb(r.Context(), id)
		if err != nil || u == "" {
			http.NotFound(w, r)
			return
		}
		e = igThumbEntry{u, time.Now()}
		igThumbMu.Lock()
		if len(igThumbs) > 5000 {
			igThumbs = map[string]igThumbEntry{}
		}
		igThumbs[id] = e
		igThumbMu.Unlock()
	}
	if !strings.HasPrefix(e.url, "https://") {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.Redirect(w, r, e.url, http.StatusFound)
}

var igIDRe = regexp.MustCompile(`^[0-9]{5,30}$`)

// byIG keeps the ads (and their daily spend) that run as one Instagram
// account; "none" keeps ads with no Instagram account.
func byIG(d audit.Dataset, ig string) audit.Dataset {
	if ig == "none" {
		ig = ""
	}
	keep := map[string]bool{}
	var ads []audit.AdRow
	for _, a := range d.Ads {
		if a.IGUser == ig {
			ads = append(ads, a)
			keep[a.ID] = true
		}
	}
	var days []audit.AdDay
	for _, x := range d.AdDaily {
		if keep[x.AdID] {
			days = append(days, x)
		}
	}
	d.Ads, d.AdDaily = ads, days
	return d
}

// adIGAccounts lists the Instagram accounts the ads run as, biggest spend
// first, with usernames where Studio can read them.
func (s *server) adIGAccounts(ctx context.Context, d audit.Dataset) []map[string]any {
	spend, ads := map[string]float64{}, map[string]int{}
	for _, a := range d.Ads {
		spend[a.IGUser] += a.Spend
		ads[a.IGUser]++
	}
	ids := make([]string, 0, len(spend))
	for id := range spend {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return spend[ids[i]] > spend[ids[j]] })
	out := []map[string]any{}
	for _, id := range ids {
		name := ""
		if id == "" {
			name = "No Instagram account (Facebook only)"
		} else if v, ok := s.igNames.Load(id); ok {
			name = v.(string)
		} else if u, err := s.Meta.Username(ctx, id); err == nil && u != "" {
			name = "@" + u
			s.igNames.Store(id, name)
		}
		key := id
		if key == "" {
			key = "none"
		}
		out = append(out, map[string]any{"id": key, "name": name, "spend": spend[id], "ads": ads[id]})
	}
	return out
}
