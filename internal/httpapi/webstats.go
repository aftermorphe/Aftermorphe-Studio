package httpapi

// First-party website analytics: the public site sends a small beacon per
// page view (no cookies, no third parties). Counts are kept per day (India
// time) in memory and added to that day's "webstats" record in Notion every
// few minutes, so several Studio instances can each add their share.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

// webDay is one day of website counts.
type webDay struct {
	Views     float64            `json:"views"`
	Visitors  float64            `json:"visitors"`    // unique visitors that day
	New       float64            `json:"newVisitors"` // first visit ever
	Sessions  float64            `json:"sessions"`
	Multi     float64            `json:"multi"`   // sessions that saw a second page
	TimeSec   float64            `json:"timeSec"` // seconds on page, summed
	TimeN     float64            `json:"timeN"`   // page visits with a time
	Pages     map[string]float64 `json:"pages,omitempty"`
	Sources   map[string]float64 `json:"sources,omitempty"`   // per session
	Devices   map[string]float64 `json:"devices,omitempty"`   // per visitor
	Campaigns map[string]float64 `json:"campaigns,omitempty"` // per session
	Hours     map[string]float64 `json:"hours,omitempty"`     // views by hour (IST)
}

func bump(m *map[string]float64, k string, v float64) {
	if k == "" || v == 0 {
		return
	}
	if *m == nil {
		*m = map[string]float64{}
	}
	(*m)[k] += v
}

func (d *webDay) add(o *webDay) {
	d.Views += o.Views
	d.Visitors += o.Visitors
	d.New += o.New
	d.Sessions += o.Sessions
	d.Multi += o.Multi
	d.TimeSec += o.TimeSec
	d.TimeN += o.TimeN
	for _, p := range []struct{ dst, src *map[string]float64 }{{&d.Pages, &o.Pages}, {&d.Sources, &o.Sources}, {&d.Devices, &o.Devices}, {&d.Campaigns, &o.Campaigns}, {&d.Hours, &o.Hours}} {
		for k, v := range *p.src {
			bump(p.dst, k, v)
		}
	}
}

// trim keeps the 150 biggest keys of each breakdown so a day fits in one record.
func (d *webDay) trim() {
	for _, m := range []*map[string]float64{&d.Pages, &d.Sources, &d.Campaigns} {
		if len(*m) <= 150 {
			continue
		}
		type kv struct {
			k string
			v float64
		}
		var l []kv
		for k, v := range *m {
			l = append(l, kv{k, v})
		}
		sort.Slice(l, func(i, j int) bool { return l[i].v > l[j].v })
		n := map[string]float64{}
		for _, x := range l[:149] {
			n[x.k] = x.v
		}
		for _, x := range l[149:] {
			n["(other)"] += x.v
		}
		*m = n
	}
}

type webTracker struct {
	mu      sync.Mutex
	pending map[string]*webDay // not yet added to Notion
	flushed time.Time
	flushMu sync.Mutex
}

func (t *webTracker) day(d string) *webDay {
	if t.pending == nil {
		t.pending = map[string]*webDay{}
	}
	if t.pending[d] == nil {
		t.pending[d] = &webDay{}
	}
	return t.pending[d]
}

var botUA = regexp.MustCompile(`(?i)bot|crawl|spider|slurp|preview|headless|lighthouse|pagespeed|monitor|curl|wget|python|go-http`)

func deviceOf(ua string) string {
	l := strings.ToLower(ua)
	switch {
	case strings.Contains(l, "ipad") || strings.Contains(l, "tablet") || (strings.Contains(l, "android") && !strings.Contains(l, "mobile")):
		return "Tablet"
	case strings.Contains(l, "mobi") || strings.Contains(l, "iphone") || strings.Contains(l, "android"):
		return "Mobile"
	default:
		return "Desktop"
	}
}

// sourceOf names where a session came from: its UTM source, else the
// referring site, else Direct. ok is false for a link from our own site.
func sourceOf(utm, ref, ownHost string) (string, bool) {
	if utm = strings.TrimSpace(utm); utm != "" {
		return clipStr(strings.ToLower(utm), 40), true
	}
	if ref == "" {
		return "Direct", true
	}
	u, err := url.Parse(ref)
	if err != nil || u.Host == "" {
		return "Direct", true
	}
	h := strings.TrimPrefix(strings.ToLower(u.Hostname()), "www.")
	if h == ownHost || strings.HasSuffix(h, ".run.app") && h == ownHost {
		return "", false
	}
	for _, m := range []struct{ has, name string }{
		{"instagram", "Instagram"}, {"facebook", "Facebook"}, {"fb.", "Facebook"}, {"google.", "Google"}, {"bing.", "Bing"},
		{"linkedin", "LinkedIn"}, {"lnkd.in", "LinkedIn"}, {"t.co", "X / Twitter"}, {"twitter", "X / Twitter"}, {"x.com", "X / Twitter"},
		{"youtube", "YouTube"}, {"whatsapp", "WhatsApp"}, {"wa.me", "WhatsApp"}, {"chatgpt", "ChatGPT"}, {"perplexity", "Perplexity"},
		{"duckduckgo", "DuckDuckGo"}, {"yahoo", "Yahoo"}, {"reddit", "Reddit"},
	} {
		if strings.Contains(h, m.has) {
			return m.name, true
		}
	}
	return clipStr(h, 60), true
}

type hitIn struct {
	Kind     string  `json:"k"` // "view" or "time"
	Path     string  `json:"p"`
	Ref      string  `json:"r"`
	Src      string  `json:"us"`
	Medium   string  `json:"um"`
	Campaign string  `json:"uc"`
	Visitor  bool    `json:"v"`  // first view today
	New      bool    `json:"n"`  // first view ever
	Session  bool    `json:"s"`  // first view of a session
	Second   bool    `json:"s2"` // second view of a session
	Sec      float64 `json:"sec"`
}

func cleanPath(p string) string {
	if u, err := url.Parse(p); err == nil {
		p = u.Path
	}
	if p == "" || !strings.HasPrefix(p, "/") {
		p = "/"
	}
	if len(p) > 1 {
		p = strings.TrimSuffix(p, "/")
	}
	if strings.HasSuffix(p, ".html") {
		p = strings.TrimSuffix(p, ".html")
		if p == "/index" {
			p = "/"
		}
	}
	return clipStr(p, 100)
}

// publicHit records one beacon from the public website.
func (s *server) publicHit(w http.ResponseWriter, r *http.Request) {
	defer w.WriteHeader(http.StatusNoContent)
	if o := r.Header.Get("Origin"); o != "" && !s.originOK(o, r) {
		return
	}
	if botUA.MatchString(r.UserAgent()) || r.UserAgent() == "" || !s.hitLimit.Allow(s.clientIP(r)) {
		return
	}
	var in hitIn
	r.Body = http.MaxBytesReader(w, r.Body, 4<<10)
	if json.NewDecoder(r.Body).Decode(&in) != nil {
		return
	}
	s.recordHit(in, r.UserAgent(), strings.TrimPrefix(strings.ToLower(hostOnly(r.Host)), "www."), time.Now())
	if s.Coll != nil && time.Since(s.web.lastFlush()) > 3*time.Minute {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		s.flushWeb(ctx)
		cancel()
	}
}

func hostOnly(h string) string {
	if i := strings.LastIndex(h, ":"); i > 0 && !strings.Contains(h[i:], "]") {
		return h[:i]
	}
	return h
}

func (s *server) recordHit(in hitIn, ua, ownHost string, at time.Time) {
	t := at.In(ist)
	s.web.mu.Lock()
	defer s.web.mu.Unlock()
	d := s.web.day(t.Format("2006-01-02"))
	if in.Kind == "time" {
		if in.Sec > 0 && in.Sec < 3*3600 {
			d.TimeSec += in.Sec
			d.TimeN++
		}
		return
	}
	d.Views++
	bump(&d.Pages, cleanPath(in.Path), 1)
	bump(&d.Hours, t.Format("15"), 1)
	if in.Visitor {
		d.Visitors++
		bump(&d.Devices, deviceOf(ua), 1)
	}
	if in.New {
		d.New++
	}
	if in.Second {
		d.Multi++
	}
	if in.Session {
		src, ok := sourceOf(in.Src, in.Ref, ownHost)
		if !ok {
			src = "Direct"
		}
		d.Sessions++
		bump(&d.Sources, src, 1)
		bump(&d.Campaigns, clipStr(strings.TrimSpace(in.Campaign), 60), 1)
	}
}

func (t *webTracker) lastFlush() time.Time {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.flushed
}

func webDayOf(r coll.Rec) webDay {
	var d webDay
	_ = json.Unmarshal([]byte(str(r["data"])), &d)
	n := func(k string) float64 { v, _ := r[k].(float64); return v }
	d.Views, d.Visitors, d.New, d.Sessions = n("views"), n("visitors"), n("newVisitors"), n("sessions")
	return d
}

// flushWeb adds the pending counts to each day's record.
func (s *server) flushWeb(ctx context.Context) {
	s.web.flushMu.Lock()
	defer s.web.flushMu.Unlock()
	s.web.mu.Lock()
	pend := s.web.pending
	s.web.pending = nil
	s.web.flushed = time.Now()
	s.web.mu.Unlock()
	if len(pend) == 0 {
		return
	}
	failed := map[string]*webDay{}
	recs, err := s.listColl(ctx, "webstats")
	if err != nil {
		failed = pend
	} else {
		byDay := map[string]coll.Rec{}
		for _, r := range recs {
			byDay[str(r["day"])] = r
		}
		for day, delta := range pend {
			cur := webDay{}
			old, ok := byDay[day]
			if ok {
				cur = webDayOf(old)
			}
			cur.add(delta)
			cur.trim()
			rec := coll.Rec{"day": day, "views": cur.Views, "visitors": cur.Visitors, "newVisitors": cur.New, "sessions": cur.Sessions}
			brk := cur
			brk.Views, brk.Visitors, brk.New, brk.Sessions = 0, 0, 0, 0
			b, _ := json.Marshal(brk)
			rec["data"] = string(b)
			if ok {
				_, err = s.Coll.Update(ctx, "webstats", str(old["_id"]), rec)
			} else {
				_, err = s.Coll.Create(ctx, "webstats", rec)
			}
			if err != nil {
				s.Log.Warn("website stats not saved", "day", day, "err", err)
				failed[day] = delta
			}
		}
	}
	if len(failed) > 0 {
		s.web.mu.Lock()
		for day, d := range failed {
			s.web.day(day).add(d)
		}
		s.web.mu.Unlock()
	}
}

func (s *server) webFlushLoop(every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for range t.C {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		s.flushWeb(ctx)
		cancel()
	}
}

// webDays returns saved plus pending counts for each day in [from, to].
func (s *server) webDays(ctx context.Context, from, to string) (map[string]*webDay, error) {
	out := map[string]*webDay{}
	var err error
	if s.Coll != nil {
		var recs []coll.Rec
		if recs, err = s.listColl(ctx, "webstats"); err == nil {
			for _, r := range recs {
				d := str(r["day"])
				if d >= from && d <= to {
					wd := webDayOf(r)
					out[d] = &wd
				}
			}
		}
	}
	s.web.mu.Lock()
	for d, p := range s.web.pending {
		if d >= from && d <= to {
			if out[d] == nil {
				out[d] = &webDay{}
			}
			out[d].add(p)
		}
	}
	s.web.mu.Unlock()
	return out, err
}
