package audit

import (
	"math"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Bucket is one group in a breakdown (a weekday, a caption length, ...).
type Bucket struct {
	Label string  `json:"label"`
	Count int     `json:"count"`
	Avg   float64 `json:"avg"` // average reach (or views when reach is unknown)
	ER    float64 `json:"er"`  // average engagement rate, percent
}

// FormatRow compares post formats.
type FormatRow struct {
	Type      string  `json:"type"`
	Count     int     `json:"count"`
	AvgReach  float64 `json:"avgReach"`
	AvgViews  float64 `json:"avgViews"`
	AvgER     float64 `json:"avgER"`
	AvgSaves  float64 `json:"avgSaves"`
	AvgShares float64 `json:"avgShares"`
}

// PostCard is a post shown in the best/worst lists.
type PostCard struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Hook      string    `json:"hook"` // the caption's first line
	Permalink string    `json:"permalink"`
	Thumb     string    `json:"thumb,omitempty"`
	Time      time.Time `json:"time"`
	Reach     float64   `json:"reach"`
	Views     float64   `json:"views"`
	ER        float64   `json:"er"`
	Saves     float64   `json:"saves"`
	Shares    float64   `json:"shares"`
	Likes     float64   `json:"likes,omitempty"`
	Comments  float64   `json:"comments,omitempty"`
	// Paid results from ads promoting this post (Instagram's own post
	// numbers count organic activity only).
	PaidSpend        float64 `json:"paidSpend,omitempty"`
	PaidImpr         float64 `json:"paidImpressions,omitempty"`
	PaidInteractions float64 `json:"paidInteractions,omitempty"`
	PaidCur          string  `json:"paidCur,omitempty"`
}

// DaySpend is total ad spend on one day.
type DaySpend struct {
	Day   string  `json:"day"`
	Spend float64 `json:"spend"`
	Impr  float64 `json:"impressions"`
}

// AdCard is an ad in the best/worst lists.
type AdCard struct {
	Name     string  `json:"name"`
	Campaign string  `json:"campaign"`
	Spend    float64 `json:"spend"`
	CTR      float64 `json:"ctr"`
	CPC      float64 `json:"cpc"`
	ROAS     float64 `json:"roas"`
	Results  float64 `json:"results"`
	Freq     float64 `json:"frequency"`
}

// AdsReport sums up paid performance.
type AdsReport struct {
	Currency  string  `json:"currency"`
	Ads       int     `json:"ads"`
	Spend     float64 `json:"spend"`
	Impr      float64 `json:"impressions"`
	Reach     float64 `json:"reach"`
	Clicks    float64 `json:"clicks"`
	CTR       float64 `json:"ctr"` // percent
	CPC       float64 `json:"cpc"`
	CPM       float64 `json:"cpm"`
	Purchases float64 `json:"purchases"`
	Revenue   float64 `json:"revenue"`
	ROAS      float64 `json:"roas"`
	CPA       float64 `json:"cpa"`
	// Engagement the ads earned (likes, comments, saves, shares).
	Likes        float64 `json:"likes"`
	Comments     float64 `json:"comments"`
	Saves        float64 `json:"saves"`
	Shares       float64 `json:"shares"`
	Interactions float64 `json:"interactions"`
	CPI          float64 `json:"costPerInteraction"`
	// Hidden counts ads left out because they promote other accounts' posts.
	Hidden    int        `json:"hidden,omitempty"`
	Daily     []DaySpend `json:"daily,omitempty"`
	Campaigns []AdCard   `json:"campaigns"`
	Top       []AdCard   `json:"top"`
	Waste     []AdCard   `json:"waste"`    // spent with little to show
	Fatigued  []AdCard   `json:"fatigued"` // frequency above 3
}

// Report is the worked-out audit. Every number in the written analysis
// should come from here.
type Report struct {
	Account    Account            `json:"account"`
	From       time.Time          `json:"from"`
	To         time.Time          `json:"to"`
	Posts      int                `json:"posts"`
	PerWeek    float64            `json:"perWeek"`
	AvgReach   float64            `json:"avgReach"`
	AvgViews   float64            `json:"avgViews"`
	AvgER      float64            `json:"avgER"`
	AvgSaves   float64            `json:"avgSaves"`
	AvgShares  float64            `json:"avgShares"`
	ReelShare  float64            `json:"reelShare"` // percent of posts that are reels
	Totals     map[string]float64 `json:"totals,omitempty"`
	Formats    []FormatRow        `json:"formats"`
	Days       []Bucket           `json:"days"`
	Hours      []Bucket           `json:"hours"`
	BestDay    string             `json:"bestDay"`
	BestHour   string             `json:"bestHour"`
	CaptionLen []Bucket           `json:"captionLen"`
	Hashtags   []Bucket           `json:"hashtags"`
	CTA        []Bucket           `json:"cta"`
	Reels      ReelsReport        `json:"reels"`
	Top        []PostCard         `json:"top"`
	Bottom     []PostCard         `json:"bottom"`
	Ads        *AdsReport         `json:"ads,omitempty"`
	Sources    []string           `json:"sources"`
	Notes      []string           `json:"notes"`
	Made       time.Time          `json:"made"`
}

// ReelsReport looks at reels on their own.
type ReelsReport struct {
	Count     int      `json:"count"`
	AvgWatch  float64  `json:"avgWatch"` // seconds
	AvgSkip   float64  `json:"avgSkip"`  // percent
	AvgViews  float64  `json:"avgViews"`
	Durations []Bucket `json:"durations"`
}

func known(v float64) bool { return v >= 0 }

func add(vals ...float64) float64 {
	s := 0.0
	for _, v := range vals {
		if known(v) {
			s += v
		}
	}
	return s
}

// score is how far a post travelled: reach, or views when reach is unknown.
func score(p Post) float64 {
	if known(p.Reach) && p.Reach > 0 {
		return p.Reach
	}
	if known(p.Views) && p.Views > 0 {
		return p.Views
	}
	// Public data only (no reach or views): compare by interactions.
	return interactions(p)
}

func interactions(p Post) float64 { return add(p.Likes, p.Comments, p.Saves, p.Shares) }

// er is interactions as a percentage of reach (or of followers when reach
// is unknown); -1 when neither is known.
func er(p Post, followers float64) float64 {
	base := p.Reach
	if !known(base) || base <= 0 {
		base = followers
	}
	if base <= 0 {
		return -1
	}
	return interactions(p) / base * 100
}

type acc struct{ n, sum, erSum, erN float64 }

func (a *acc) add(score, er float64) {
	a.n++
	a.sum += score
	if er >= 0 {
		a.erSum += er
		a.erN++
	}
}
func (a acc) bucket(label string) Bucket {
	b := Bucket{Label: label, Count: int(a.n)}
	if a.n > 0 {
		b.Avg = round(a.sum / a.n)
	}
	if a.erN > 0 {
		b.ER = round2(a.erSum / a.erN)
	}
	return b
}

func round(v float64) float64  { return math.Round(v) }
func round2(v float64) float64 { return math.Round(v*100) / 100 }

func mean(xs []float64) float64 {
	n, s := 0.0, 0.0
	for _, x := range xs {
		if known(x) {
			n++
			s += x
		}
	}
	if n == 0 {
		return -1
	}
	return s / n
}

var (
	hashtagRe = regexp.MustCompile(`#[\p{L}\p{N}_]+`)
	ctaRe     = regexp.MustCompile(`(?i)\b(comment|link in bio|dm\b|save this|share this|tag a|shop now|order now|book now|click|swipe|follow for)`)
)

// Hook is the first line of a caption, trimmed to 120 characters.
func Hook(c string) string {
	c = strings.TrimSpace(c)
	if i := strings.IndexAny(c, "\r\n"); i >= 0 {
		c = c[:i]
	}
	c = strings.TrimSpace(hashtagRe.ReplaceAllString(c, ""))
	if r := []rune(c); len(r) > 120 {
		c = string(r[:117]) + "…"
	}
	return c
}

var dayNames = []string{"Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"}
var hourSlots = []struct {
	from, to int
	label    string
}{{0, 6, "12am–6am"}, {6, 9, "6–9am"}, {9, 12, "9am–12pm"}, {12, 15, "12–3pm"}, {15, 18, "3–6pm"}, {18, 21, "6–9pm"}, {21, 24, "9pm–12am"}}

// Analyze works out the audit from a dataset. Posts outside [from, to] are
// ignored; zero times mean no limit.
func Analyze(d Dataset, from, to time.Time) Report {
	r := Report{Account: d.Account, Sources: d.Sources, Notes: append([]string{}, d.Notes...), Totals: d.Totals, Made: time.Now()}
	var posts []Post
	for _, p := range d.Posts {
		if p.Time.IsZero() || (!from.IsZero() && p.Time.Before(from)) || (!to.IsZero() && p.Time.After(to)) {
			continue
		}
		posts = append(posts, p)
	}
	sort.Slice(posts, func(i, j int) bool { return posts[i].Time.Before(posts[j].Time) })
	r.Posts = len(posts)
	if len(posts) > 0 {
		r.From, r.To = posts[0].Time, posts[len(posts)-1].Time
		weeks := r.To.Sub(r.From).Hours() / 24 / 7
		if weeks < 1 {
			weeks = 1
		}
		r.PerWeek = round2(float64(len(posts)) / weeks)
	}
	if !from.IsZero() {
		r.From = from
	}
	if !to.IsZero() {
		r.To = to
	}
	fol := d.Account.Followers
	var reaches, views, ers, saves, shares []float64
	formats := map[string]*struct {
		acc
		views, saves, shares []float64
	}{}
	days := make([]acc, 7)
	hours := make([]acc, len(hourSlots))
	capLen := make([]acc, 3)
	tags := make([]acc, 4)
	cta := make([]acc, 2)
	var reels []Post
	for _, p := range posts {
		s, e := score(p), er(p, fol)
		reaches = append(reaches, p.Reach)
		views = append(views, p.Views)
		ers = append(ers, e)
		saves = append(saves, p.Saves)
		shares = append(shares, p.Shares)
		f := formats[p.Type]
		if f == nil {
			f = &struct {
				acc
				views, saves, shares []float64
			}{}
			formats[p.Type] = f
		}
		f.add(s, e)
		f.views, f.saves, f.shares = append(f.views, p.Views), append(f.saves, p.Saves), append(f.shares, p.Shares)
		t := p.Time.In(IST)
		days[(int(t.Weekday())+6)%7].add(s, e)
		for i, h := range hourSlots {
			if t.Hour() >= h.from && t.Hour() < h.to {
				hours[i].add(s, e)
			}
		}
		n := len([]rune(p.Caption))
		switch {
		case n < 80:
			capLen[0].add(s, e)
		case n <= 300:
			capLen[1].add(s, e)
		default:
			capLen[2].add(s, e)
		}
		switch h := len(hashtagRe.FindAllString(p.Caption, -1)); {
		case h == 0:
			tags[0].add(s, e)
		case h <= 5:
			tags[1].add(s, e)
		case h <= 15:
			tags[2].add(s, e)
		default:
			tags[3].add(s, e)
		}
		if ctaRe.MatchString(p.Caption) {
			cta[0].add(s, e)
		} else {
			cta[1].add(s, e)
		}
		if p.Type == "REEL" || p.Type == "VIDEO" && p.AvgWatchSec >= 0 {
			reels = append(reels, p)
		}
	}
	r.AvgReach, r.AvgViews, r.AvgER = round(mean(reaches)), round(mean(views)), round2(mean(ers))
	r.AvgSaves, r.AvgShares = round2(mean(saves)), round2(mean(shares))
	if r.Posts > 0 {
		r.ReelShare = round(float64(len(reels)) / float64(r.Posts) * 100)
	}
	for t, f := range formats {
		b := f.bucket(t)
		r.Formats = append(r.Formats, FormatRow{Type: t, Count: b.Count, AvgReach: b.Avg, AvgViews: round(mean(f.views)), AvgER: b.ER, AvgSaves: round2(mean(f.saves)), AvgShares: round2(mean(f.shares))})
	}
	sort.Slice(r.Formats, func(i, j int) bool { return r.Formats[i].AvgReach > r.Formats[j].AvgReach })
	for i, a := range days {
		r.Days = append(r.Days, a.bucket(dayNames[i]))
	}
	for i, a := range hours {
		r.Hours = append(r.Hours, a.bucket(hourSlots[i].label))
	}
	r.BestDay, r.BestHour = best(r.Days), best(r.Hours)
	for i, l := range []string{"Short (under 80 characters)", "Medium (80–300)", "Long (over 300)"} {
		r.CaptionLen = append(r.CaptionLen, capLen[i].bucket(l))
	}
	for i, l := range []string{"No hashtags", "1–5 hashtags", "6–15 hashtags", "16+ hashtags"} {
		r.Hashtags = append(r.Hashtags, tags[i].bucket(l))
	}
	r.CTA = []Bucket{cta[0].bucket("With a call to action"), cta[1].bucket("Without one")}
	r.Reels = reelsReport(reels, fol)
	r.Top, r.Bottom = ranked(posts, fol)
	if len(d.Ads) > 0 {
		r.Ads = adsReport(d, r.From, r.To)
		paid := paidByPost(d.Ads, posts)
		for _, l := range [][]PostCard{r.Top, r.Bottom} {
			for i := range l {
				if p, ok := paid[l[i].ID]; ok {
					l[i].PaidSpend, l[i].PaidImpr, l[i].PaidInteractions, l[i].PaidCur = round2(p.Spend), p.Impr, p.Likes, r.Ads.Currency
				}
			}
		}
	}
	if r.Posts > 0 && !known(mean(reaches)) {
		r.Notes = append(r.Notes, "Reach wasn't available, so posts are compared by views.")
	}
	if r.Posts > 0 && r.Posts < 8 {
		r.Notes = append(r.Notes, "Fewer than 8 posts in the period: patterns are indicative only.")
	}
	return r
}

// best is the bucket with the highest average among those with at least
// two posts (or one, when nothing has two).
func best(bs []Bucket) string {
	label, top, need := "", -1.0, 2
	for pass := 0; pass < 2 && label == ""; pass++ {
		for _, b := range bs {
			if b.Count >= need && b.Avg > top {
				label, top = b.Label, b.Avg
			}
		}
		need = 1
	}
	return label
}

func reelsReport(reels []Post, fol float64) ReelsReport {
	rr := ReelsReport{Count: len(reels)}
	if len(reels) == 0 {
		return rr
	}
	var w, s, v []float64
	dur := make([]acc, 4)
	for _, p := range reels {
		w, s, v = append(w, p.AvgWatchSec), append(s, p.SkipRate), append(v, p.Views)
		sc, e := score(p), er(p, fol)
		switch d := p.DurationSec; {
		case !known(d):
		case d < 15:
			dur[0].add(sc, e)
		case d < 30:
			dur[1].add(sc, e)
		case d < 60:
			dur[2].add(sc, e)
		default:
			dur[3].add(sc, e)
		}
	}
	rr.AvgWatch, rr.AvgSkip, rr.AvgViews = round2(mean(w)), round2(mean(s)), round(mean(v))
	for i, l := range []string{"Under 15s", "15–30s", "30–60s", "Over 60s"} {
		if dur[i].n > 0 {
			rr.Durations = append(rr.Durations, dur[i].bucket(l))
		}
	}
	return rr
}

func ranked(posts []Post, fol float64) (top, bottom []PostCard) {
	type scored struct {
		c PostCard
		s float64
	}
	all := make([]scored, 0, len(posts))
	for _, p := range posts {
		all = append(all, scored{PostCard{ID: p.ID, Type: p.Type, Hook: Hook(p.Caption), Permalink: p.Permalink, Thumb: p.Thumb, Time: p.Time, Reach: p.Reach, Views: p.Views, ER: round2(er(p, fol)), Saves: p.Saves, Shares: p.Shares, Likes: p.Likes, Comments: p.Comments}, score(p)})
	}
	sort.SliceStable(all, func(i, j int) bool { return all[i].s > all[j].s })
	cards := make([]PostCard, len(all))
	for i, x := range all {
		cards[i] = x.c
	}
	n := min(5, len(cards)/2)
	if len(cards) == 1 {
		n = 1
	}
	top = cards[:n]
	for i := len(cards) - 1; i >= len(cards)-n && i >= n; i-- {
		bottom = append(bottom, cards[i])
	}
	return top, bottom
}

// paidByPost adds up the ads promoting each post (by media id or link). The
// returned AdRow's Likes holds all interactions.
func paidByPost(ads []AdRow, posts []Post) map[string]AdRow {
	byLink := map[string]string{}
	ids := map[string]bool{}
	for _, p := range posts {
		ids[p.ID] = true
		if p.Permalink != "" {
			byLink[NormPermalink(p.Permalink)] = p.ID
		}
	}
	out := map[string]AdRow{}
	for _, a := range ads {
		pid := ""
		for _, id := range a.MediaIDs {
			if ids[id] {
				pid = id
				break
			}
		}
		if pid == "" && a.Permalink != "" {
			pid = byLink[NormPermalink(a.Permalink)]
		}
		if pid == "" {
			continue
		}
		cur := out[pid]
		cur.Spend += add(a.Spend)
		cur.Impr += add(a.Impr)
		cur.Likes += add(a.Likes) + add(a.Comments) + add(a.Saves) + add(a.Shares)
		out[pid] = cur
	}
	return out
}

func adsReport(d Dataset, from, to time.Time) *AdsReport {
	a := &AdsReport{Currency: d.Currency, Ads: len(d.Ads), Hidden: len(d.Excluded)}
	if a.Currency == "" {
		a.Currency = "INR"
	}
	camps := map[string]*AdCard{}
	var cards []AdCard
	for _, x := range d.Ads {
		a.Spend += add(x.Spend)
		a.Impr += add(x.Impr)
		a.Reach += add(x.Reach)
		a.Clicks += add(x.Clicks)
		a.Purchases += add(x.Purchases)
		a.Revenue += add(x.Revenue)
		a.Likes += add(x.Likes)
		a.Comments += add(x.Comments)
		a.Saves += add(x.Saves)
		a.Shares += add(x.Shares)
		c := card(x)
		cards = append(cards, c)
		k := x.Campaign
		if k == "" {
			k = "(no campaign name)"
		}
		cp := camps[k]
		if cp == nil {
			cp = &AdCard{Name: k}
			camps[k] = cp
		}
		cp.Spend += add(x.Spend)
		cp.Results += add(x.Results)
		cp.ROAS += add(x.Revenue) // summed, divided below
		cp.CTR += add(x.Impr)     // impressions, for the CTR below
		cp.CPC += add(x.Clicks)   // clicks, for the CPC below
	}
	if a.Impr > 0 {
		a.CTR = round2(a.Clicks / a.Impr * 100)
		a.CPM = round2(a.Spend / a.Impr * 1000)
	}
	if a.Clicks > 0 {
		a.CPC = round2(a.Spend / a.Clicks)
	}
	if a.Spend > 0 && a.Revenue > 0 {
		a.ROAS = round2(a.Revenue / a.Spend)
	}
	if a.Purchases > 0 {
		a.CPA = round2(a.Spend / a.Purchases)
	}
	a.Interactions = a.Likes + a.Comments + a.Saves + a.Shares
	if a.Interactions > 0 {
		a.CPI = round2(a.Spend / a.Interactions)
	}
	a.Daily = dailySpend(d, from, to)
	a.Spend, a.Revenue = round2(a.Spend), round2(a.Revenue)
	for _, cp := range camps {
		rev, impr, clicks := cp.ROAS, cp.CTR, cp.CPC
		cp.ROAS, cp.CTR, cp.CPC = 0, 0, 0
		if cp.Spend > 0 && rev > 0 {
			cp.ROAS = round2(rev / cp.Spend)
		}
		if impr > 0 {
			cp.CTR = round2(clicks / impr * 100)
		}
		if clicks > 0 {
			cp.CPC = round2(cp.Spend / clicks)
		}
		cp.Spend = round2(cp.Spend)
		a.Campaigns = append(a.Campaigns, *cp)
	}
	sort.Slice(a.Campaigns, func(i, j int) bool { return a.Campaigns[i].Spend > a.Campaigns[j].Spend })
	// Best: ROAS when there is revenue, else CTR, among ads with real spend.
	minSpend := a.Spend / float64(max(len(cards), 1)) * 0.25
	var eligible []AdCard
	for _, c := range cards {
		if c.Spend >= minSpend {
			eligible = append(eligible, c)
		}
	}
	useROAS := a.Revenue > 0
	sort.SliceStable(eligible, func(i, j int) bool {
		if useROAS {
			return eligible[i].ROAS > eligible[j].ROAS
		}
		return eligible[i].CTR > eligible[j].CTR
	})
	a.Top = eligible[:min(5, len(eligible))]
	for _, c := range cards {
		if c.Spend > 0 && c.Spend >= 2*minSpend && c.Results <= 0 && c.ROAS <= 0 {
			a.Waste = append(a.Waste, c)
		}
		if c.Freq > 3 {
			a.Fatigued = append(a.Fatigued, c)
		}
	}
	sort.Slice(a.Waste, func(i, j int) bool { return a.Waste[i].Spend > a.Waste[j].Spend })
	a.Waste = a.Waste[:min(5, len(a.Waste))]
	sort.Slice(a.Fatigued, func(i, j int) bool { return a.Fatigued[i].Freq > a.Fatigued[j].Freq })
	a.Fatigued = a.Fatigued[:min(5, len(a.Fatigued))]
	return a
}

func card(x AdRow) AdCard {
	c := AdCard{Name: x.Name, Campaign: x.Campaign, Spend: round2(add(x.Spend)), Results: add(x.Results), Freq: round2(add(x.Frequency))}
	if x.Purchases > 0 && c.Results <= 0 {
		c.Results = x.Purchases
	}
	if x.Impr > 0 && known(x.Clicks) {
		c.CTR = round2(x.Clicks / x.Impr * 100)
	}
	if x.Clicks > 0 && known(x.Spend) {
		c.CPC = round2(x.Spend / x.Clicks)
	}
	if x.Spend > 0 && x.Revenue > 0 {
		c.ROAS = round2(x.Revenue / x.Spend)
	}
	return c
}

// dailySpend totals spend per day for the ads that are counted, filling
// days without spend so the chart keeps its shape.
func dailySpend(d Dataset, from, to time.Time) []DaySpend {
	if len(d.AdDaily) == 0 {
		return nil
	}
	counted := map[string]bool{}
	for _, a := range d.Ads {
		counted[a.ID] = true
	}
	byDay := map[string]*DaySpend{}
	first, last := "", ""
	for _, r := range d.AdDaily {
		if !counted[r.AdID] || r.Day == "" {
			continue
		}
		x := byDay[r.Day]
		if x == nil {
			x = &DaySpend{Day: r.Day}
			byDay[r.Day] = x
		}
		x.Spend += r.Spend
		x.Impr += r.Impr
		if first == "" || r.Day < first {
			first = r.Day
		}
		if r.Day > last {
			last = r.Day
		}
	}
	if first == "" {
		return nil
	}
	start, _ := time.Parse("2006-01-02", first)
	end, _ := time.Parse("2006-01-02", last)
	if !from.IsZero() {
		if f := from.UTC().Truncate(24 * time.Hour); f.Before(start) {
			start = f
		}
	}
	if !to.IsZero() {
		if t := to.UTC().Truncate(24 * time.Hour); t.After(end) {
			end = t
		}
	}
	var out []DaySpend
	for day := start; !day.After(end) && len(out) < 400; day = day.AddDate(0, 0, 1) {
		k := day.Format("2006-01-02")
		if x := byDay[k]; x != nil {
			out = append(out, DaySpend{Day: k, Spend: round2(x.Spend), Impr: x.Impr})
		} else {
			out = append(out, DaySpend{Day: k})
		}
	}
	return out
}
