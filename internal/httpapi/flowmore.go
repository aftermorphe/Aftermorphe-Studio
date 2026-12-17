package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
)

// ---- Apify ----

var actorRe = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,60}[/~][A-Za-z0-9_.-]{1,80}$`)

// apifyRun runs an Apify actor once per distinct input and turns its
// dataset into items.
func (rt *flowRT) apifyRun(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	tok := rt.s.Keys.Get("apify", "token")
	if tok == "" {
		return nil, 0, "", errors.New("Apify isn't connected: add your API token in Connections → Apify")
	}
	actor := strings.TrimSpace(flows.Str(n, "actor"))
	if !actorRe.MatchString(actor) {
		return nil, 0, "", errors.New("write the actor as username/actor-name, as on apify.com")
	}
	actor = strings.Replace(actor, "/", "~", 1)
	max := limitN(n, "max", 300, 1000)
	wait := int(math.Max(30, math.Min(290, flows.Num(n, "wait"))))
	keep := flows.Bool(n, "keep")
	base := "https://api.apify.com"
	if rt.s.ApifyBase != "" {
		base = rt.s.ApifyBase
	}
	seen := map[string]bool{}
	o := outs{}
	runs, got := 0, 0
	for _, it := range in {
		raw := rt.fill(flows.Str(n, "input"), it)
		if seen[raw] {
			continue
		}
		seen[raw] = true
		var input any
		if err := json.Unmarshal([]byte(raw), &input); err != nil {
			return o, 0, "", fmt.Errorf("the input isn't valid JSON after filling in the fields: %v", err)
		}
		if runs >= 10 {
			return o, 0, fmt.Sprintf("stopped after 10 runs; %d results", got), nil
		}
		runs++
		body, _ := json.Marshal(input)
		u := fmt.Sprintf("%s/v2/acts/%s/run-sync-get-dataset-items?timeout=%d&limit=%d&clean=true", base, url.PathEscape(actor), wait, max)
		cctx, cancel := context.WithTimeout(ctx, time.Duration(wait+20)*time.Second)
		req, _ := http.NewRequestWithContext(cctx, http.MethodPost, u, bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+tok)
		req.Header.Set("Content-Type", "application/json")
		resp, err := (&http.Client{}).Do(req)
		if err != nil {
			cancel()
			return o, 0, "", errors.New("Apify couldn't be reached or the run took too long")
		}
		b, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		cancel()
		switch {
		case resp.StatusCode == http.StatusUnauthorized:
			return o, 0, "", errors.New("Apify refused the token: check it in Connections → Apify")
		case resp.StatusCode == http.StatusPaymentRequired:
			return o, 0, "", errors.New("your Apify account is out of credit")
		case resp.StatusCode == http.StatusNotFound:
			return o, 0, "", fmt.Errorf("Apify has no actor called %q", flows.Str(n, "actor"))
		case resp.StatusCode == http.StatusRequestTimeout:
			return o, 0, "", errors.New("the Apify run took longer than the wait: raise “Wait up to” or ask for fewer results")
		case resp.StatusCode >= 300:
			var e struct {
				Error struct{ Message string } `json:"error"`
			}
			_ = json.Unmarshal(b, &e)
			return o, 0, "", fmt.Errorf("Apify: %s", firstNonEmpty(e.Error.Message, resp.Status))
		}
		var rows []map[string]any
		if err := json.Unmarshal(b, &rows); err != nil {
			return o, 0, "", errors.New("Apify sent results Studio couldn't read")
		}
		for _, r := range rows {
			x := flows.Item{}
			if keep {
				x = flows.Copy(it)
			}
			for k, v := range r {
				x[k] = v
			}
			o.add("", x)
			got++
			if len(o[""]) >= flows.MaxItems*4 {
				break
			}
		}
	}
	return o, 0, fmt.Sprintf("%d runs, %d results", runs, got), nil
}

// ---- Group by ----

func groupItems(n flows.Node, in []flows.Item, fill func(string, flows.Item) string) outs {
	by, countAs := flows.Str(n, "by"), strings.TrimSpace(flows.Str(n, "count"))
	minF, maxF, listF := strings.TrimSpace(flows.Str(n, "min")), strings.TrimSpace(flows.Str(n, "max")), strings.TrimSpace(flows.Str(n, "list"))
	cap1 := func(s string) string {
		if s == "" {
			return s
		}
		return strings.ToUpper(s[:1]) + s[1:]
	}
	type grp struct {
		it         flows.Item
		n          int
		lo, hi     time.Time
		loS, hiS   string
		vals, seen map[string]bool
		list       []any
	}
	var order []string
	gs := map[string]*grp{}
	for _, it := range in {
		k := strings.ToLower(strings.TrimSpace(fill(by, it)))
		if k == "" {
			continue
		}
		g, ok := gs[k]
		if !ok {
			g = &grp{it: flows.Copy(it), seen: map[string]bool{}}
			gs[k] = g
			order = append(order, k)
		}
		g.n++
		for _, f := range []string{minF, maxF} {
			if f == "" {
				continue
			}
			s := flows.ValueText(flows.Get(it, f))
			t, ok := flows.ParseDate(s)
			if !ok {
				continue
			}
			if f == minF && (g.lo.IsZero() || t.Before(g.lo)) {
				g.lo, g.loS = t, s
			}
			if f == maxF && (g.hi.IsZero() || t.After(g.hi)) {
				g.hi, g.hiS = t, s
			}
		}
		if listF != "" {
			if v := strings.TrimSpace(flows.ValueText(flows.Get(it, listF))); v != "" && !g.seen[v] && len(g.list) < 5 {
				g.seen[v] = true
				g.list = append(g.list, v)
			}
		}
		for k, v := range it { // fill gaps from later items of the group
			if flows.ValueText(g.it[k]) == "" && flows.ValueText(v) != "" {
				g.it[k] = v
			}
		}
	}
	o := outs{}
	for _, k := range order {
		g := gs[k]
		if countAs != "" {
			g.it[countAs] = float64(g.n)
		}
		if minF != "" && g.loS != "" {
			g.it["first"+cap1(minF)] = g.loS
		}
		if maxF != "" && g.hiS != "" {
			g.it["last"+cap1(maxF)] = g.hiS
		}
		if listF != "" {
			g.it[listF+"s"] = g.list
		}
		o.add("", g.it)
	}
	return o
}

// ---- Instagram profile ----

// igStats sums up a public Instagram profile.
func igStats(d audit.Dataset) map[string]any {
	a := d.Account
	posts := append([]audit.Post(nil), d.Posts...)
	sort.Slice(posts, func(i, j int) bool { return posts[i].Time.After(posts[j].Time) })
	var inter float64
	n := min(len(posts), 12)
	for _, p := range posts[:n] {
		inter += max(p.Likes, 0) + max(p.Comments, 0)
	}
	eng := 0.0
	if n > 0 && a.Followers > 0 {
		eng = math.Round(inter/float64(n)/a.Followers*10000) / 100
	}
	month := 0
	for _, p := range posts {
		if time.Since(p.Time) <= 30*24*time.Hour {
			month++
		}
	}
	last := ""
	if len(posts) > 0 {
		last = posts[0].Time.In(ist).Format("2006-01-02")
	}
	return map[string]any{"handle": a.Username, "name": firstNonEmpty(a.Name, a.Username), "bio": a.Bio, "website": a.Website, "picture": a.Picture,
		"followers": a.Followers, "posts": a.Media, "engagement": eng, "perWeek": math.Round(float64(month)/30*7*10) / 10, "lastPost": last, "recentPosts": posts}
}

var igUserRe = regexp.MustCompile(`^[a-z0-9._]{1,30}$`)

// igHandle reads a username, @handle or instagram.com link.
func igHandle(s string) string {
	u := strings.TrimPrefix(strings.TrimSpace(s), "@")
	if i := strings.Index(u, "instagram.com/"); i >= 0 {
		u = strings.Split(strings.Trim(u[i+len("instagram.com/"):], "/"), "/")[0]
	}
	u = strings.ToLower(strings.SplitN(u, "?", 2)[0])
	if !igUserRe.MatchString(u) {
		return ""
	}
	return u
}

func (rt *flowRT) igLookup(ctx context.Context, n flows.Node, in []flows.Item) (outs, int, string, error) {
	s := rt.s
	own := s.Keys.Get("meta", "account")
	if !s.Meta.Configured() || own == "" {
		return nil, 0, "", errors.New("connect Meta and Studio's Instagram account first (Connections → Meta)")
	}
	field, drop := flows.Str(n, "field"), flows.Bool(n, "drop")
	looked := 0
	return rt.each(ctx, n, in, 3, func(ctx context.Context, _ int, it flows.Item) (string, []flows.Item, error) {
		o := flows.Copy(it)
		h := igHandle(flows.ValueText(flows.Get(it, field)))
		if h == "" {
			if drop {
				return "", nil, nil
			}
			return "", []flows.Item{o}, nil
		}
		if err := rt.take(&looked, 200, "Instagram lookups"); err != nil {
			return "", nil, err
		}
		cctx, cancel := context.WithTimeout(ctx, 30*time.Second)
		d, err := s.Meta.Discover(cctx, own, h)
		cancel()
		if err != nil { // personal accounts and missing ones can't be read
			if drop {
				return "", nil, nil
			}
			o["igError"] = trunc(err.Error(), 200)
			return "", []flows.Item{o}, nil
		}
		st := igStats(d)
		o["instagram"], o["igFollowers"], o["igPosts"], o["igEngagement"] = st["handle"], st["followers"], float64(toInt(st["posts"])), st["engagement"]
		o["igPerWeek"], o["igLastPost"], o["igBio"], o["igWebsite"], o["igName"] = st["perWeek"], st["lastPost"], st["bio"], st["website"], st["name"]
		if flows.ValueText(o["website"]) == "" && flows.ValueText(st["website"]) != "" {
			o["website"] = st["website"]
		}
		return "", []flows.Item{o}, nil
	})
}

func toInt(v any) int {
	switch x := v.(type) {
	case int:
		return x
	case float64:
		return int(x)
	}
	return 0
}

// ---- new sheet for a workflow ----

// flowNewSheet creates a Google Sheet with the tabs and columns a
// workflow's sheet blocks use, and returns its link.
func (s *server) flowNewSheet(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Title string     `json:"title"`
		Tabs  []string   `json:"tabs"`
		Heads [][]string `json:"headers"`
		Rows  [][]any    `json:"rows"` // example rows for the first tab
	}
	if err := readJSON(w, r, &in, 64<<10); err != nil || len(in.Tabs) == 0 || len(in.Tabs) > 10 {
		writeErr(w, http.StatusBadRequest, "Say which tabs the sheet needs.")
		return
	}
	if !s.Google.Configured() {
		writeErr(w, http.StatusConflict, "Connect Google in Connections first.")
		return
	}
	title := trunc(firstNonEmpty(strings.TrimSpace(in.Title), "Studio workflow"), 100)
	ns, err := s.Google.CreateSheet(r.Context(), title, in.Tabs, in.Heads)
	if err == nil && len(in.Rows) > 0 && len(in.Rows) <= 50 {
		err = s.Google.AppendRows(r.Context(), ns.ID, in.Tabs[0], in.Rows)
	}
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, ns)
}
