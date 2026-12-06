package httpapi

import (
	"fmt"
	"html/template"
	"math"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

type bar struct {
	Label, Val, Sub string
	W               int
	Best            bool
}

func bars(bs []audit.Bucket, best string) []bar { return barsOf(bs, best, false) }

// nonEmpty drops groups without posts.
func nonEmpty(bs []audit.Bucket, best string) []bar { return barsOf(bs, best, true) }

func barsOf(bs []audit.Bucket, best string, skipEmpty bool) []bar {
	mx := 0.0
	for _, b := range bs {
		mx = math.Max(mx, b.Avg)
	}
	var out []bar
	for _, b := range bs {
		if skipEmpty && b.Count == 0 {
			continue
		}
		w := 0
		if mx > 0 {
			w = int(math.Round(b.Avg / mx * 100))
		}
		sub := fmt.Sprintf("%d post%s", b.Count, plural(b.Count))
		if b.Count > 0 && b.ER > 0 {
			sub += fmt.Sprintf(" · %.2f%% engagement", b.ER)
		}
		out = append(out, bar{Label: b.Label, Val: fmtNum(b.Avg), Sub: sub, W: w, Best: b.Label == best && b.Count > 0})
	}
	return out
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

type kpi struct{ Label, Val, Sub, Col string }

// reportPage prepares everything the report template shows.
func reportPage(rec coll.Rec, v auditView) map[string]any {
	r, w := v.Report, v.Writeup
	cols := []string{"pink", "lav", "butter", "sage", "peach", "sky"}
	hasIG := r.Posts > 0
	fol, folSub := fmtNum(r.Account.Followers), ""
	if r.Account.Followers <= 0 {
		fol, folSub = "n/a", "not in the uploaded data"
	}
	kp := []kpi{
		{"Followers", fol, folSub, ""},
		{"Posts a week", fmt.Sprintf("%.1f", r.PerWeek), fmt.Sprintf("%d posts in the period", r.Posts), ""},
		{"Average reach", fmtNum(r.AvgReach), "accounts per post", ""},
		{"Engagement rate", pctStr(r.AvgER), "interactions ÷ reach", ""},
		{"Reels", fmt.Sprintf("%.0f%%", r.ReelShare), "of posts", ""},
		{"Saves + shares", fmtNum(math.Max(r.AvgSaves, 0) + math.Max(r.AvgShares, 0)), "per post", ""},
	}
	for i := range kp {
		kp[i].Col = cols[i%len(cols)]
	}
	var fmts []audit.Bucket
	for _, f := range r.Formats {
		fmts = append(fmts, audit.Bucket{Label: niceType(f.Type), Count: f.Count, Avg: f.AvgReach, ER: f.AvgER})
	}
	bestFmt := ""
	if len(r.Formats) > 0 {
		bestFmt = niceType(r.Formats[0].Type)
	}
	out := map[string]any{
		"Name": auditName(rec), "Client": str(rec["client"]), "Handle": auditHandle(rec, r), "Account": r.Account,
		"Byline": byline(str(rec["client"]), periodStr(r.From, r.To), "prepared "+w.Made.In(ist).Format("2 January 2006")),
		"W":      w, "R": r, "KPIs": kp, "HasIG": hasIG, "TotalKPIs": totalKPIs(r.Totals),
		"Formats": bars(fmts, bestFmt), "FormatRows": r.Formats, "Days": bars(r.Days, r.BestDay), "Hours": nonEmpty(r.Hours, r.BestHour),
		"CapLen": nonEmpty(r.CaptionLen, ""), "Tags": nonEmpty(r.Hashtags, ""), "CTA": nonEmpty(r.CTA, ""),
		"Durations": bars(r.Reels.Durations, ""), "Sources": strings.Join(r.Sources, ", "), "Notes": r.Notes,
	}
	if r.Reels.Count > 0 {
		rk := []kpi{{"Reels", fmt.Sprint(r.Reels.Count), "in the period", "lav"}, {"Average views", fmtNum(r.Reels.AvgViews), "per reel", "sky"}}
		if r.Reels.AvgWatch >= 0 {
			rk = append(rk, kpi{"Average watch time", secStr(r.Reels.AvgWatch), "per view", "butter"})
		}
		if r.Reels.AvgSkip >= 0 {
			rk = append(rk, kpi{"Skip rate", pctStr(r.Reels.AvgSkip), "swiped away in the first seconds", "pink"})
		}
		out["ReelKPIs"] = rk
	}
	if a := r.Ads; a != nil {
		out["AdKPIs"] = adKPIs(a)
		out["HasROAS"] = a.ROAS > 0
		if len(a.Daily) > 1 {
			out["SpendBars"] = spendBars(a.Daily, a.Currency)
		}
		if !hasIG {
			// No Instagram data: lead with the ad numbers instead of empty cards.
			out["KPIs"], out["AdsInTop"] = out["AdKPIs"], true
		}
	} else if !hasIG {
		out["KPIs"] = nil
	}
	out["Period"], out["Made"] = periodStr(r.From, r.To), w.Made.In(ist).Format("2 January 2006")
	if r.Ads != nil {
		out["Cur"] = r.Ads.Currency
	}
	addReportStructure(out, r, w, hasIG)
	return out
}

// addReportStructure adds what the document layout needs: a scorecard for
// the executive summary, the top priorities, section numbers for the
// contents, the campaign list split for the appendix, and the definitions.
func addReportStructure(out map[string]any, r audit.Report, w *audit.Writeup, hasIG bool) {
	var score []kpi
	if hasIG {
		score = append(score, kpi{"Followers", fmtNum(r.Account.Followers), "", "pink"})
		if v, ok := r.Totals["reach_30d"]; ok {
			score = append(score, kpi{"Reach, last 30 days", fmtNum(v), "unique accounts, organic + ads", "butter"})
		}
		score = append(score, kpi{"Average reach per post", fmtNum(r.AvgReach), fmt.Sprintf("%d posts in the period", r.Posts), "lav"},
			kpi{"Engagement rate", pctStr(r.AvgER), "interactions ÷ reach", "sage"})
	}
	if a := r.Ads; a != nil {
		score = append(score, kpi{"Ad spend", money(a.Currency, a.Spend), fmt.Sprintf("%d ads", a.Ads), "peach"})
		if a.Purchases > 0 {
			score = append(score, kpi{"Return on ad spend", roasStr(a.ROAS), "revenue ÷ spend", "sky"})
		} else {
			score = append(score, kpi{"Cost per link click", money(a.Currency, a.CPC), pctStr(a.CTR) + " click-through", "sky"})
		}
	}
	if len(score) > 6 {
		score = score[:6]
	}
	out["Scorecard"] = score

	// Top priorities: High first, then the rest, in the writer's order.
	var top []audit.Rec
	if w != nil {
		for _, pass := range []bool{true, false} {
			for _, x := range w.Recommendations {
				if (x.Priority == "High") == pass && len(top) < 3 {
					top = append(top, x)
				}
			}
		}
	}
	out["TopRecs"] = top

	// Section numbers, in reading order, for the sections that have content.
	num := map[string]string{}
	var toc [][2]string
	addSec := func(key, title string, on bool) {
		if on {
			num[key] = fmt.Sprintf("%02d", len(toc)+1)
			toc = append(toc, [2]string{key, title})
		}
	}
	hasW := w != nil
	addSec("summary", "Executive summary", true)
	addSec("account", "Account overview", hasIG)
	addSec("content", "Content performance", hasIG || (hasW && (len(w.Content) > 0 || len(w.Reels) > 0)))
	addSec("ads", "Paid performance", r.Ads != nil)
	addSec("recs", "Recommendations", hasW && len(w.Recommendations) > 0)
	addSec("plan", "30-day plan", hasW && len(w.Plan) > 0)
	out["Num"], out["TOC"] = num, toc

	if a := r.Ads; a != nil {
		n := min(10, len(a.Campaigns))
		out["CampTop"], out["CampMore"] = a.Campaigns[:n], len(a.Campaigns)-n
	}
}

// adKPIs are the six headline ad numbers. Without purchase tracking, return
// on ad spend and purchases would only ever read n/a and 0, so reach and
// clicks take their place; when the ads earned likes, saves and shares,
// interactions and their cost are shown.
func adKPIs(a *audit.AdsReport) []kpi {
	cur := func(v float64) string { return money(a.Currency, v) }
	spend := kpi{"Spend", cur(a.Spend), fmt.Sprintf("%d ad%s · %s impressions", a.Ads, plural(a.Ads), fmtNum(a.Impr)), "peach"}
	inter := kpi{"Interactions", fmtNum(a.Interactions), fmt.Sprintf("%s likes · %s comments · %s saves · %s shares", fmtNum(a.Likes), fmtNum(a.Comments), fmtNum(a.Saves), fmtNum(a.Shares)), "sage"}
	clicks := kpi{"Link clicks", fmtNum(a.Clicks), pctStr(a.CTR) + " click-through", "sky"}
	cpc := kpi{"Cost per click", cur(a.CPC), cur(a.CPM) + " per 1,000 impressions", "pink"}
	switch {
	case a.Purchases > 0 && a.Interactions > 0:
		return []kpi{spend, {"Return on ad spend", roasStr(a.ROAS), "revenue ÷ spend", "butter"}, {"Purchases", fmtNum(a.Purchases), costPer(a), "lav"}, inter, clicks, cpc}
	case a.Purchases > 0:
		return []kpi{spend, {"Return on ad spend", roasStr(a.ROAS), "revenue ÷ spend", "butter"}, {"Purchases", fmtNum(a.Purchases), costPer(a), "lav"},
			{"Reach", fmtNum(a.Reach), "people who saw the ads", "sage"}, clicks, cpc}
	case a.Interactions > 0:
		return []kpi{spend, {"Reach", fmtNum(a.Reach), "people who saw the ads", "butter"}, inter, clicks, {"Cost per interaction", cur(a.CPI), "", "lav"}, cpc}
	}
	return []kpi{spend, {"Reach", fmtNum(a.Reach), "people who saw the ads", "butter"}, {"Clicks", fmtNum(a.Clicks), "", "lav"},
		{"Click-through rate", pctStr(a.CTR), "clicks ÷ impressions", "sky"}, {"Cost per click", cur(a.CPC), "", "sage"}, {"CPM", cur(a.CPM), "cost per 1,000 impressions", "pink"}}
}

// totalKPIs are Instagram's account totals for the last 30 days. They
// include activity from ads.
func totalKPIs(t map[string]float64) []kpi {
	defs := []struct{ key, label, sub, col string }{
		{"reach_30d", "Reach", "unique accounts", "butter"}, {"views_30d", "Views", "", "lav"},
		{"accounts_engaged_30d", "Accounts engaged", "", "sage"}, {"total_interactions_30d", "Interactions", "likes, comments, saves, shares", "pink"},
		{"profile_views_30d", "Profile views", "", "sky"}, {"website_clicks_30d", "Website clicks", "from the profile", "peach"},
	}
	var ks []kpi
	for _, d := range defs {
		if v, ok := t[d.key]; ok {
			ks = append(ks, kpi{d.label, fmtNum(v), d.sub, d.col})
		}
	}
	return ks
}

type spendBar struct {
	Day, Label, Val string
	H               int
}

// spendBars turns daily spend into bar heights, with a date label on about
// six evenly spaced days.
func spendBars(ds []audit.DaySpend, cur string) []spendBar {
	mx := 0.0
	for _, d := range ds {
		mx = math.Max(mx, d.Spend)
	}
	step := max(1, len(ds)/6)
	out := make([]spendBar, 0, len(ds))
	for i, d := range ds {
		b := spendBar{Day: d.Day, Val: money(cur, d.Spend)}
		if mx > 0 {
			b.H = int(math.Round(d.Spend / mx * 100))
		}
		if i%step == 0 {
			if t, err := time.Parse("2006-01-02", d.Day); err == nil {
				b.Label = t.Format("2 Jan")
			}
		}
		out = append(out, b)
	}
	return out
}

// money writes an amount with its currency symbol where there's a common one.
func money(cur string, v float64) string {
	switch strings.ToUpper(cur) {
	case "INR":
		return "₹" + fmtNum(v)
	case "USD":
		return "$" + fmtNum(v)
	case "EUR":
		return "€" + fmtNum(v)
	case "GBP":
		return "£" + fmtNum(v)
	case "":
		return fmtNum(v)
	}
	return cur + " " + fmtNum(v)
}

// auditHandle is the Instagram handle to show: the pulled profile's, else the
// one the audit was created with.
func auditHandle(rec coll.Rec, r audit.Report) string {
	if r.Account.Username != "" {
		return r.Account.Username
	}
	return strings.TrimPrefix(strings.TrimSpace(str(rec["handle"])), "@")
}

// byline joins the parts that are set with " · ".
func byline(parts ...string) string {
	var out []string
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, " · ")
}

func niceType(t string) string {
	switch t {
	case "REEL":
		return "Reels"
	case "CAROUSEL":
		return "Carousels"
	case "IMAGE":
		return "Single images"
	case "VIDEO":
		return "Videos"
	}
	return t
}

func pctStr(v float64) string {
	if v < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.2f%%", v)
}

func secStr(v float64) string {
	if v < 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.1fs", v)
}

func roasStr(v float64) string {
	if v <= 0 {
		return "n/a"
	}
	return fmt.Sprintf("%.2fx", v)
}

func costPer(a *audit.AdsReport) string {
	if a.CPA <= 0 {
		return ""
	}
	return fmt.Sprintf("%s %s each", a.Currency, fmtNum(a.CPA))
}

func periodStr(a, b time.Time) string {
	if a.IsZero() || b.IsZero() {
		return ""
	}
	return a.In(ist).Format("2 Jan") + " – " + b.In(ist).Format("2 Jan 2006")
}

var auditTmpl = template.Must(template.New("audit").Funcs(template.FuncMap{
	"num": fmtNum, "money": money, "inc": func(i int) int { return i + 1 }, "pct": pctStr, "roas": roasStr, "type": niceType,
	"date": func(t time.Time) string {
		if t.IsZero() {
			return ""
		}
		return t.In(ist).Format("2 Jan, 3:04 pm")
	},
	"lower": strings.ToLower,
}).Parse(auditHTML))

const auditHTML = `{{define "head"}}<!doctype html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1">
<meta name="robots" content="noindex,nofollow"><title>{{.}} · Aftermorphe audit</title>
<link rel="preconnect" href="https://fonts.googleapis.com"><link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link href="https://fonts.googleapis.com/css2?family=Barlow+Condensed:wght@600;700&family=Inter:wght@400;500;600&display=swap" rel="stylesheet">
<style>
:root{--bg:#F4F0E8;--paper:#FFFDF8;--ink:#141312;--mute:#6B665E;--line:#E4DDD0;--pink:#F7C0CE;--lav:#C9CDF3;--butter:#F8E07A;--sage:#C6DEA8;--peach:#F8C4A0;--sky:#C2E2EF;--hd:"Barlow Condensed","Arial Narrow",sans-serif;--tx:Inter,system-ui,sans-serif}
*{box-sizing:border-box}body{margin:0;background:var(--bg);color:var(--ink);font:16px/1.55 var(--tx)}
.wrap{max-width:1040px;margin:0 auto;padding:28px 20px 60px}
.top{display:flex;justify-content:space-between;align-items:center;gap:12px;margin-bottom:28px}
.brand{font:700 15px var(--tx);letter-spacing:.32em}.chip{display:inline-flex;align-items:center;gap:6px;background:var(--butter);border-radius:999px;padding:4px 12px;font-size:13px;font-weight:600}
h1,h2,h3{font-family:var(--hd);text-transform:uppercase;line-height:1;margin:0}
h1{font-size:clamp(40px,7vw,76px)}h1 span{color:#9a948a}
h2{font-size:clamp(28px,4vw,40px);margin:46px 0 14px}h3{font-size:22px;margin:0 0 8px}
.lead{font-size:clamp(20px,2.4vw,26px);line-height:1.35;font-weight:500;margin:18px 0 10px;max-width:46ch}
.mute{color:var(--mute)}.small{font-size:13px}
.card{background:var(--paper);border:1px solid var(--line);border-radius:22px;padding:20px}
.grid{display:grid;gap:12px}.g2{grid-template-columns:repeat(2,minmax(0,1fr))}.g3{grid-template-columns:repeat(3,minmax(0,1fr))}.g4{grid-template-columns:repeat(4,minmax(0,1fr))}
.spend{display:flex;align-items:flex-end;gap:2px;height:150px;margin-top:10px;border-bottom:1px solid var(--line)}.spend span{flex:1;background:var(--ink);border-radius:3px 3px 0 0;min-height:1px;opacity:.85}.spendx{display:flex;gap:2px;font-size:11px;opacity:.7;margin-top:4px}.spendx span{flex:1;white-space:nowrap}
.kpi{border-radius:20px;padding:16px 18px;color:#141312}.kpi small{display:block;font-size:13px;font-weight:600}.kpi b{display:block;font:700 40px/1.05 var(--hd);margin:6px 0 2px}.kpi i{font-style:normal;font-size:12px;opacity:.75}
.pt{padding:12px 0;border-top:1px solid var(--line)}.pt:first-of-type{border-top:0}.pt b{display:block;margin-bottom:2px}
.bars{display:grid;gap:10px}.bar{display:grid;grid-template-columns:150px minmax(0,1fr) 70px;gap:10px;align-items:center;font-size:14px}
.bar .tr{height:14px;border-radius:999px;background:#EEE8DC;overflow:hidden}.bar .fl{height:100%;background:#141312;border-radius:999px}
.bar.best .fl{background:#E4B800}.bar .v{text-align:right;font-weight:600}.bar small{grid-column:2/4;margin-top:-6px;color:var(--mute);font-size:12px}
.post{display:grid;grid-template-columns:72px minmax(0,1fr);gap:12px;align-items:start;padding:12px 0;border-top:1px solid var(--line)}.post:first-of-type{border-top:0}
.post .th{width:72px;height:90px;border-radius:12px;background:#EEE8DC center/cover no-repeat;display:block}
.post p{margin:0 0 4px;font-weight:500}.tag{display:inline-block;font-size:12px;padding:2px 9px;border-radius:999px;background:var(--bg);margin:2px 4px 0 0}
.rec{border-left:6px solid var(--line);padding:12px 16px;border-radius:16px;background:var(--paper);border-top:1px solid var(--line);border-right:1px solid var(--line);border-bottom:1px solid var(--line)}
.rec.High{border-left-color:#E5484D}.rec.Medium{border-left-color:#E4B800}.rec.Low{border-left-color:#8BB174}
.rec .pr{font-size:12px;font-weight:600;text-transform:uppercase;letter-spacing:.06em;color:var(--mute)}.rec p{margin:4px 0}.rec em{font-style:normal;color:var(--mute);font-size:14px}
.wk{background:var(--paper);border:1px solid var(--line);border-radius:18px;padding:14px}.wk ul{margin:6px 0 0;padding-left:18px}.wk li{margin:4px 0;font-size:14px}
table{width:100%;border-collapse:collapse;font-size:14px}th,td{text-align:left;padding:8px 6px;border-top:1px solid var(--line)}th{font-weight:600;color:var(--mute);border-top:0}td.n,th.n{text-align:right}
.btn{display:inline-flex;align-items:center;justify-content:center;min-height:46px;padding:0 20px;border-radius:999px;border:0;background:#141312;color:#fff;font:600 15px var(--tx);cursor:pointer;text-decoration:none}
.btn.ghost{background:transparent;color:#141312;border:1.5px solid #141312}.btn:disabled{opacity:.5}
ol.steps{padding-left:20px}ol.steps li{margin:8px 0}
code.id{font:600 18px ui-monospace,monospace;background:var(--butter);padding:4px 10px;border-radius:10px;user-select:all}
.drop{border:2px dashed #CFC6B5;border-radius:18px;padding:22px;text-align:center;background:#FBF8F1}
.ok{background:var(--sage);border-radius:14px;padding:10px 14px;margin-top:10px}.err{background:var(--pink);border-radius:14px;padding:10px 14px;margin-top:10px}
footer{margin-top:50px;padding-top:18px;border-top:1px solid var(--line);color:var(--mute);font-size:13px}
.step .stephead{display:flex;align-items:center;gap:10px;margin-bottom:6px}.step .stephead h3{margin:0;flex:1}
.stepno{font:700 22px/1 var(--hd);background:var(--butter);border-radius:10px;width:34px;height:34px;display:grid;place-items:center}
.state{font-size:12px;font-weight:700;border-radius:999px;padding:4px 10px;white-space:nowrap;background:#EEE8DC}.state.good{background:var(--sage)}.state.wait{background:var(--butter)}
.kpi.locked{background:repeating-linear-gradient(135deg,#EEE8DC 0 10px,#F4F0E8 10px 20px);border:1px dashed #CFC6B5}.kpi.locked b{font-size:28px}
/* report document */
.wrap:has(.cover)>.top{display:none}
.cover{background:var(--ink);color:#F4F0E8;border-radius:28px;padding:34px 34px 30px;display:flex;flex-direction:column;gap:26px}
.cover .brand{color:#F4F0E8}.cover h1{font-size:clamp(44px,7vw,84px)}.cover h1 span{color:#8f897f}
.cover .kind{font:600 13px var(--tx);letter-spacing:.2em;text-transform:uppercase;color:var(--butter)}
.cover .meta{display:grid;grid-template-columns:repeat(3,minmax(0,1fr));gap:12px;border-top:1px solid #3a3733;padding-top:18px;font-size:14px}
.cover .meta b{display:block;font-size:12px;letter-spacing:.08em;text-transform:uppercase;color:#a9a399;font-weight:600;margin-bottom:2px}
.cover .hl{font-size:clamp(20px,2.4vw,27px);line-height:1.35;font-weight:500;max-width:40ch;border-left:5px solid var(--butter);padding-left:16px}
.toc{display:grid;grid-template-columns:repeat(2,minmax(0,1fr));gap:2px 24px;padding:0;margin:8px 0 0;list-style:none}.cover .toc li a{border-bottom-color:#3a3733;padding:8px 0}.cover .toc li a span{color:var(--butter)}.cover h3{color:#a9a399;font:600 12px var(--tx);letter-spacing:.12em}
.toc li a{display:flex;gap:12px;align-items:baseline;padding:10px 0;border-bottom:1px solid var(--line);color:inherit;text-decoration:none;font-weight:500}
.toc li a span{font:700 18px var(--hd);color:var(--mute);min-width:28px}
.sec{margin-top:56px}.sechead{display:flex;gap:16px;align-items:flex-end;border-bottom:2px solid var(--ink);padding-bottom:10px;margin-bottom:8px}
.sechead .no{font:700 56px/0.85 var(--hd);color:var(--butter);-webkit-text-stroke:1px var(--ink)}
.sechead h2{margin:0;font-size:clamp(30px,4vw,44px)}
.secnote{color:var(--mute);font-size:14px;margin:0 0 20px}
.sub{font:700 20px var(--hd);text-transform:uppercase;letter-spacing:.02em;margin:30px 0 10px;display:flex;gap:8px;align-items:baseline}.sub i{font-style:normal;color:var(--mute);font-size:15px}
.callout{background:var(--paper);border:1px solid var(--line);border-left:6px solid var(--butter);border-radius:16px;padding:14px 18px;margin:0 0 14px}
.callout .lbl{font-size:11px;font-weight:700;letter-spacing:.12em;text-transform:uppercase;color:var(--mute);display:block;margin-bottom:4px}
.find{padding:10px 0;border-top:1px solid var(--line);font-size:15px}.find:first-of-type{border-top:0}.find b{font-weight:600}
.col-good{border-top:5px solid #8BB174}.col-bad{border-top:5px solid #E5484D}
.prio{counter-reset:p;display:grid;gap:10px}.prio div{display:grid;grid-template-columns:44px minmax(0,1fr);gap:12px;align-items:start;background:var(--paper);border:1px solid var(--line);border-radius:16px;padding:12px 14px}
.prio div::before{counter-increment:p;content:counter(p);font:700 30px/1 var(--hd);color:var(--ink);background:var(--butter);border-radius:12px;display:grid;place-items:center;height:44px}
.prio b{display:block}.prio span{font-size:14px;color:var(--mute)}
table.recs td{vertical-align:top;padding:12px 8px}table.recs td:first-child{font:700 22px var(--hd);width:34px}
.pill{display:inline-block;font-size:11px;font-weight:700;letter-spacing:.06em;text-transform:uppercase;border-radius:999px;padding:3px 9px;white-space:nowrap}
.pill.High{background:#FAD4D5}.pill.Medium{background:var(--butter)}.pill.Low{background:var(--sage)}
dl.defs{display:grid;grid-template-columns:180px minmax(0,1fr);gap:8px 16px;font-size:14px;margin:0}dl.defs dt{font-weight:600}dl.defs dd{margin:0;color:var(--mute)}
.pdfhint{font-size:12px;color:var(--mute);margin-top:8px}
@media screen and (max-width:760px){.g2,.g3,.g4{grid-template-columns:1fr 1fr}.bar{grid-template-columns:96px minmax(0,1fr) 56px}h2{margin-top:36px}.cover .meta,.toc{grid-template-columns:1fr}.sechead .no{font-size:42px}}
@media screen and (max-width:480px){.g2{grid-template-columns:1fr}dl.defs{grid-template-columns:1fr}}
@page{size:A4;margin:14mm 12mm 16mm;
  @bottom-left{content:"Aftermorphe · Instagram & ads audit";font:9px Inter,sans-serif;color:#6B665E}
  @bottom-right{content:"Page " counter(page) " of " counter(pages);font:9px Inter,sans-serif;color:#6B665E}}
@page:first{@bottom-left{content:none}@bottom-right{content:none}}
@media print{
  *{-webkit-print-color-adjust:exact!important;print-color-adjust:exact!important}
  html,body{background:#fff}body{font-size:12.5px}
  .wrap{max-width:none;padding:0}
  .g2{grid-template-columns:repeat(2,minmax(0,1fr))!important}.g3{grid-template-columns:repeat(3,minmax(0,1fr))!important}.g4{grid-template-columns:repeat(4,minmax(0,1fr))!important}
  .bar{grid-template-columns:120px minmax(0,1fr) 56px!important;font-size:12px}
  .cover{min-height:265mm;justify-content:space-between;break-after:page;border-radius:0;margin:-14mm -12mm 0;padding:22mm 18mm}
  .cover .top{margin:0}
  .sec{margin-top:34px}.sec.major{break-before:page;margin-top:0}
  .card.posts{break-inside:auto}
  .card,.kpi,.rec,.wk,.post,.callout,.find,.prio div,tr,.bar{break-inside:avoid}
  h2,h3,.sub,.sechead{break-after:avoid}
  .kpi b{font-size:30px}.sechead .no{font-size:46px}
  .noprint{display:none!important}a{color:inherit;text-decoration:none}
  footer{margin-top:24px}
}
</style></head><body><div class="wrap">
<div class="top"><span class="brand">AFTERMORPHE</span><span class="chip">Instagram &amp; ads audit</span></div>{{end}}

{{define "foot"}}<footer>Made by Aftermorphe · Your brand, after the morph.</footer></div></body></html>{{end}}

{{define "missing"}}{{template "head" "Not found"}}<h1>Link not found</h1><p class="lead">This audit link isn't valid any more. Ask Aftermorphe for a new one.</p>{{template "foot"}}{{end}}

{{define "intake"}}{{template "head" .Name}}
<h1>{{if .Handle}}@{{.Handle}}{{else}}{{.Client}}{{end}} <span>audit</span></h1>
<p class="lead">{{if .Client}}Hi {{.Client}}, {{else}}Hi, {{end}}here’s a first look at your Instagram. Connect in two short steps and we’ll build your full audit: what’s working, what isn’t and what to change.</p>
<div id="banner">{{if eq .Status "Data in"}}<p class="ok">We have your data{{if .Sources}} ({{.Sources}}){{end}}. Your audit is being prepared; this page will show it when it’s ready.</p>{{end}}</div>

{{with .Preview}}<section style="margin-top:26px"><div class="sub" style="margin-top:0">Your public snapshot <i>· what anyone can see on @{{.Account.Username}}</i></div>
<div class="grid g3">
<div class="kpi" style="background:var(--pink)"><small>Followers</small><b>{{num .Account.Followers}}</b><i>{{num .Account.Media}} posts in total</i></div>
<div class="kpi" style="background:var(--butter)"><small>Average likes</small><b>{{num .AvgLikes}}</b><i>per post, last {{.Posts}} posts</i></div>
<div class="kpi" style="background:var(--lav)"><small>Average comments</small><b>{{num .AvgComments}}</b><i>per post</i></div>
<div class="kpi" style="background:var(--sage)"><small>Engagement</small><b>{{pct .ER}}</b><i>likes and comments ÷ followers</i></div>
<div class="kpi" style="background:var(--peach)"><small>Reels</small><b>{{printf "%.0f%%" .ReelShare}}</b><i>of recent posts</i></div>
<div class="kpi locked"><small>Reach, saves, shares, watch time, ads</small><b>Locked</b><i>unlocks when you connect below</i></div>
</div>
{{if .Top}}<div class="card" style="margin-top:12px"><h3>Your most-liked recent posts</h3>{{range .Top}}{{template "post" .}}{{end}}</div>{{end}}
</section>{{end}}

<section style="margin-top:34px"><div class="sub" style="margin-top:0">Connect in two steps <i>· read-only, about 3 minutes</i></div>
<div class="card" style="display:flex;flex-wrap:wrap;align-items:center;justify-content:space-between;gap:12px;margin-bottom:16px"><p class="small" style="margin:0"><b>Step-by-step guide</b> with screenshots of every screen, what each status means and what to do if something doesn’t work (PDF).</p><a class="btn ghost" href="/guides/aftermorphe-audit-connection-guide.pdf" download>Download the guide</a></div>
<div class="grid g2">
<div class="card step"><div class="stephead"><span class="stepno">1</span><h3>Your ad account</h3><span class="state" id="st-ad">Not added</span></div>
<p class="small mute">Skip this if you don’t run ads or boost posts.</p>
{{if .CanRequest}}<label class="small" for="act"><b>Ad account ID</b></label>
<div style="display:flex;gap:8px;margin:6px 0 4px;flex-wrap:wrap"><input id="act" inputmode="numeric" placeholder="e.g. 619238401064656" value="{{.AdAccount}}" style="flex:1;min-width:200px;border:1px solid var(--line);border-radius:12px;padding:11px 12px;font:inherit"><button class="btn" type="button" id="req">Send request</button></div>
<p class="small mute" style="margin:0">Find it in <b>Ads Manager</b>: it’s the number under your account name at the top left, or after <code>act=</code> in the address bar.</p>
<div id="reqMsg"></div>
<p class="small" style="margin-bottom:0">Then approve it: Meta sends you a request from <b>Aftermorphe</b> in <b>Business Suite → Notifications</b> (also under <b>Settings → Requests</b>). Tap <b>Approve</b>; that’s it.</p>
{{else}}<p class="small">In <b>Business Suite → Settings → Business assets → Ad accounts</b>, choose your ad account → <b>Assign partner</b> → paste the Business ID from step 2 → <b>View performance</b>.</p>{{end}}
</div>
<div class="card step"><div class="stephead"><span class="stepno">2</span><h3>Your Instagram</h3><span class="state" id="st-ig">Waiting</span></div>
<p class="small mute">Meta only lets you share Instagram yourself, so this one takes a few taps.</p>
{{if .Business}}<p style="margin:8px 0">Aftermorphe’s Business ID: <code class="id" id="bid">{{.Business}}</code> <button class="btn ghost" style="min-height:36px;padding:0 12px;font-size:13px" type="button" id="copyId">Copy</button></p>{{else}}<p class="err small">Ask Aftermorphe for their Business ID before you start.</p>{{end}}
<ol class="steps small">
<li>Open <b>business.facebook.com</b> → <b>Settings</b> → <b>Partners</b>.</li>
<li><b>Add</b> → <b>Give a partner access to your assets</b> → paste the Business ID.</li>
<li>Choose <b>Instagram accounts</b> → your account → turn on <b>Insights</b> only → <b>Next</b> → check it says Aftermorphe → <b>Confirm</b>.</li>
</ol>
<button class="btn ghost" type="button" id="done">I’ve done this, check now</button></div>
</div>
<div class="card" style="margin-top:12px"><div class="grid g2">
<div><h3>What we’ll see</h3><ul class="small" style="margin:6px 0 0;padding-left:18px"><li>Reach, views, saves, shares and reel watch time for your posts</li><li>Your ad and boost results: spend, clicks, engagement</li></ul></div>
<div><h3>What we can’t do</h3><ul class="small" style="margin:6px 0 0;padding-left:18px"><li>Post, comment, message or change anything</li><li>Spend money or see your payment details</li><li>Keep access if you remove it: <b>Settings → Partners</b> at any time</li></ul></div>
</div></div>
<p class="small mute" style="margin-top:10px">Once you’ve shared, Aftermorphe connects it on our side (usually within a few hours) and your data is pulled automatically; this page updates by itself.</p>
</section>

<details class="card" style="margin-top:22px"><summary style="cursor:pointer;font-weight:600">Prefer not to share access? Upload your exports instead</summary>
<ol class="steps small">
<li><b>Instagram posts:</b> Meta Business Suite → <b>Insights → Content</b> → last 90 days → <b>Export data</b> → CSV.</li>
<li><b>Ads</b> (if you run any): Ads Manager → switch the table to <b>Ads</b> → last 90 days → <b>Export → CSV</b>.</li>
</ol>
<form id="up" class="drop"><input type="file" id="files" name="files" accept=".csv,text/csv" multiple required><br><br><button class="btn" type="submit">Upload</button></form>
<div id="upMsg"></div></details>
<p class="small mute" style="margin-top:22px">We only use your data to prepare this audit. It stays in Aftermorphe’s private workspace and isn’t shared with anyone else.</p>
<script>
(function(){
 var t={{.Token}};
 function el(id){return document.getElementById(id)}
 function msg(id,ok,text){var e=el(id);if(!e)return;e.className=ok?'ok':'err';e.textContent=text;}
 var c=el('copyId');if(c)c.onclick=function(){navigator.clipboard&&navigator.clipboard.writeText(el('bid').textContent).then(function(){c.textContent='Copied'});};
 var L={connected:['Connected','good'],shared:['Shared: Aftermorphe is connecting it','wait'],requested:['Waiting for your approval','wait'],waiting:['Waiting','idle'],none:['Not added','idle']};
 function show(id,v){var e=el(id);if(!e)return;var x=L[v]||L.waiting;e.textContent=x[0];e.className='state '+x[1];}
 function poll(){fetch('/a/'+t+'/status').then(function(r){return r.json()}).then(function(j){var s=j.connect||{};show('st-ig',s.instagram);show('st-ad',s.adAccount);
   if(s.pulling){el('banner').innerHTML='<p class="ok">Connected. We’re pulling your data now…</p>';}
   else if(j.status==='Data in'){el('banner').innerHTML='<p class="ok">We have your data. Your audit is being prepared; this page will show it when it’s ready.</p>';}
   else if(j.status==='Ready'||j.status==='Shared'){location.reload();}}).catch(function(){});}
 poll();setInterval(poll,20000);
 var d=el('done');if(d)d.onclick=function(){d.textContent='Checking…';poll();setTimeout(function(){d.textContent='I’ve done this, check now'},3000);};
 var q=el('req');if(q)q.onclick=function(){var v=el('act').value.trim();if(!v){msg('reqMsg',false,'Add your ad account ID.');return;}q.disabled=true;q.textContent='Sending…';
  fetch('/a/'+t+'/request',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({adAccount:v})})
  .then(function(r){return r.json().then(function(j){if(!r.ok)throw new Error(j.error||'Something went wrong');var a=j.adAccount||{};
    if(a.ok){msg('reqMsg',true,'Request sent. Approve it in Business Suite → Notifications.');show('st-ad','requested');}else{msg('reqMsg',false,a.error||'Meta didn’t accept the request.');}
    q.disabled=false;q.textContent='Send again';})})
  .catch(function(e){q.disabled=false;q.textContent='Send request';msg('reqMsg',false,e.message);});};
 el('up').onsubmit=function(e){e.preventDefault();var f=el('files').files;if(!f.length)return;
  var fd=new FormData();for(var i=0;i<f.length;i++)fd.append('files',f[i]);var b=this.querySelector('button');b.disabled=true;b.textContent='Uploading…';
  fetch('/a/'+t+'/upload',{method:'POST',body:fd}).then(function(r){return r.json().then(function(j){if(!r.ok)throw new Error(j.error||'Upload failed');
   msg('upMsg',true,'Received: '+j.files.join('; ')+'. Thank you!');b.textContent='Upload more';b.disabled=false;})})
  .catch(function(e){b.disabled=false;b.textContent='Upload';msg('upMsg',false,e.message);});};
})();
</script>
{{template "foot"}}{{end}}

{{define "bars"}}<div class="bars">{{range .}}<div class="bar{{if .Best}} best{{end}}"><span>{{.Label}}</span><span class="tr"><span class="fl" style="width:{{.W}}%;display:block"></span></span><span class="v">{{.Val}}</span><small>{{.Sub}}</small></div>{{end}}</div>{{end}}
{{define "points"}}{{range .}}<div class="pt"><b>{{.Title}}</b>{{.Detail}}</div>{{end}}{{end}}
{{define "kpis"}}{{range .}}<div class="kpi" style="background:var(--{{.Col}})"><small>{{.Label}}</small><b>{{.Val}}</b><i>{{.Sub}}</i></div>{{end}}{{end}}
{{define "post"}}<div class="post">{{if .Thumb}}<a class="th" href="{{.Permalink}}" target="_blank" rel="noopener" style="background-image:url('{{.Thumb}}')"></a>{{else}}<a class="th" href="{{.Permalink}}" target="_blank" rel="noopener"></a>{{end}}
<div><p>{{if .Hook}}“{{.Hook}}”{{else}}<span class="mute">No caption</span>{{end}}</p><span class="tag">{{type .Type}}</span><span class="tag">{{date .Time}}</span>{{if ge .Reach 0.0}}<span class="tag">Reach {{num .Reach}}</span>{{end}}{{if gt .Views 0.0}}<span class="tag">Views {{num .Views}}</span>{{end}}{{if lt .Reach 0.0}}{{if gt .Likes 0.0}}<span class="tag">{{num .Likes}} likes</span>{{end}}{{if gt .Comments 0.0}}<span class="tag">{{num .Comments}} comments</span>{{end}}{{end}}{{if gt .ER 0.0}}<span class="tag">{{pct .ER}} engagement</span>{{end}}{{if gt .Saves 0.0}}<span class="tag">{{num .Saves}} saves</span>{{end}}{{if gt .Shares 0.0}}<span class="tag">{{num .Shares}} shares</span>{{end}}{{if gt .PaidSpend 0.0}}<span class="tag" style="background:var(--butter)">Boosted {{money .PaidCur .PaidSpend}} · {{num .PaidImpr}} paid impressions{{if gt .PaidInteractions 0.0}} · {{num .PaidInteractions}} paid interactions{{end}}</span>{{end}}</div></div>{{end}}

{{define "report"}}{{template "head" .Name}}
<section class="cover">
<div class="top" style="margin:0"><span class="brand">AFTERMORPHE</span><span class="kind">Instagram &amp; Meta Ads audit</span></div>
<div><h1>{{if .Handle}}@{{.Handle}}{{else}}{{.Client}}{{end}} <span>audit</span></h1>
{{with .W.Headline}}<p class="hl" style="margin-top:22px">{{.}}</p>{{end}}</div>
<div><h3>Contents</h3><ol class="toc">{{range $i, $t := .TOC}}<li><a href="#{{index $t 0}}"><span>{{index $.Num (index $t 0)}}</span>{{index $t 1}}</a></li>{{end}}<li><a href="#appendix"><span>A</span>Appendix: campaigns, method &amp; definitions</a></li></ol></div>
<div class="meta"><div><b>Prepared for</b>{{if .Client}}{{.Client}}{{else}}@{{.Handle}}{{end}}</div><div><b>Period</b>{{if .Period}}{{.Period}}{{else}}Latest data{{end}}</div><div><b>Prepared by</b>Aftermorphe · {{.Made}}</div></div>
</section>

<div class="noprint" style="margin-top:18px;display:flex;gap:14px;align-items:center;flex-wrap:wrap"><button class="btn ghost" type="button" onclick="window.print()">Download PDF</button><span class="pdfhint" style="margin:0">In the print window choose “Save as PDF” and A4.</span></div>

<section class="sec" id="summary"><div class="sechead"><span class="no">{{index .Num "summary"}}</span><h2>Executive summary</h2></div>
<p class="secnote">The short version: what we found, the numbers that matter and what to do first.</p>
{{with .W.Summary}}<p style="max-width:75ch;font-size:17px">{{.}}</p>{{end}}
{{if .Scorecard}}<div class="sub">Key numbers</div><div class="grid g3">{{template "kpis" .Scorecard}}</div>{{end}}
{{if .TopRecs}}<div class="sub">Top priorities</div><div class="prio">{{range .TopRecs}}<div><p style="margin:0"><b>{{.Title}}</b>{{if .Impact}}<span>{{.Impact}}</span>{{end}}</p></div>{{end}}</div>{{end}}
{{if or .W.Working .W.NotWorking}}<div class="sub">Key findings</div><div class="grid g2">
<div class="card col-good"><h3>Strengths</h3>{{range .W.Working}}<div class="find"><b>{{.Title}}.</b> {{.Detail}}</div>{{end}}</div>
<div class="card col-bad"><h3>Gaps</h3>{{range .W.NotWorking}}<div class="find"><b>{{.Title}}.</b> {{.Detail}}</div>{{end}}</div></div>{{end}}
</section>

{{if index .Num "account"}}<section class="sec" id="account"><div class="sechead"><span class="no">{{index .Num "account"}}</span><h2>Account overview</h2></div>
<p class="secnote">The profile today and Instagram’s own account totals.</p>
<div class="sub">Profile <i>· the posts in the period</i></div><div class="grid g3">{{template "kpis" .KPIs}}</div>
{{if .TotalKPIs}}<div class="sub">Last 30 days <i>· account totals, organic + ads; reach counts each person once</i></div><div class="grid g3">{{template "kpis" .TotalKPIs}}</div>{{end}}
</section>{{end}}

{{if index .Num "content"}}<section class="sec major" id="content"><div class="sechead"><span class="no">{{index .Num "content"}}</span><h2>Content performance</h2></div>
<p class="secnote">Which formats, topics, hooks and posting times earn reach and engagement. Post numbers are organic only.</p>
{{if .W.Content}}<div class="callout"><span class="lbl">What the data says</span>{{range .W.Content}}<div class="find"><b>{{.Title}}.</b> {{.Detail}}</div>{{end}}</div>{{end}}
{{if .Formats}}<div class="sub">Formats</div><div class="grid g2"><div class="card"><h3>Average reach by format</h3>{{template "bars" .Formats}}</div>
<div class="card"><table><tr><th>Format</th><th class="n">Posts</th><th class="n">Saves</th><th class="n">Shares</th><th class="n">Engagement</th></tr>
{{range .FormatRows}}<tr><td>{{type .Type}}</td><td class="n">{{.Count}}</td><td class="n">{{num .AvgSaves}}</td><td class="n">{{num .AvgShares}}</td><td class="n">{{pct .AvgER}}</td></tr>{{end}}</table>
<p class="small mute">Saves and shares are averages per post.</p></div></div>{{end}}
{{if .ReelKPIs}}<div class="sub">Reels</div><div class="grid g4">{{template "kpis" .ReelKPIs}}</div>
{{if or .W.Reels .Durations}}<div class="grid g2" style="margin-top:12px">{{if .W.Reels}}<div class="card">{{range .W.Reels}}<div class="find"><b>{{.Title}}.</b> {{.Detail}}</div>{{end}}</div>{{end}}{{if .Durations}}<div class="card"><h3>Reach by length</h3>{{template "bars" .Durations}}</div>{{end}}</div>{{end}}{{end}}
{{if .R.Posts}}<div class="sub">When to post <i>· average reach; highlighted = best slot with at least two posts</i></div><div class="grid g2"><div class="card"><h3>By day</h3>{{template "bars" .Days}}</div><div class="card"><h3>By time (IST)</h3>{{template "bars" .Hours}}</div></div>
<div class="sub">Captions</div><div class="grid g3"><div class="card"><h3>Length</h3>{{template "bars" .CapLen}}</div><div class="card"><h3>Hashtags</h3>{{template "bars" .Tags}}</div><div class="card"><h3>Call to action</h3>{{template "bars" .CTA}}</div></div>{{end}}
{{if .R.Top}}<div class="sub">Best and weakest posts <i>· by reach</i></div><div class="grid g2"><div class="card posts col-good"><h3>Reached the most people</h3>{{range .R.Top}}{{template "post" .}}{{end}}</div>
{{if .R.Bottom}}<div class="card posts col-bad"><h3>Reached the fewest</h3>{{range .R.Bottom}}{{template "post" .}}{{end}}</div>{{end}}</div>{{end}}
</section>{{end}}

{{with .R.Ads}}<section class="sec major" id="ads"><div class="sechead"><span class="no">{{index $.Num "ads"}}</span><h2>Paid performance</h2></div>
<p class="secnote">Ads and boosted posts{{if $.Period}}, {{$.Period}}{{end}}.{{if .Hidden}} Only ads promoting {{if $.Handle}}@{{$.Handle}}{{else}}the account’s own{{end}} posts are counted: {{.Hidden}} ad{{if ne .Hidden 1}}s{{end}} for other accounts {{if eq .Hidden 1}}was{{else}}were{{end}} left out.{{end}}</p>
{{if $.W.Ads}}<div class="callout"><span class="lbl">What the data says</span>{{range $.W.Ads}}<div class="find"><b>{{.Title}}.</b> {{.Detail}}</div>{{end}}</div>{{end}}
<div class="sub">Results</div><div class="grid g3">{{template "kpis" $.AdKPIs}}</div>
{{if $.SpendBars}}<div class="card" style="margin-top:12px"><h3>Spend per day</h3><div class="spend">{{range $.SpendBars}}<span style="height:{{.H}}%" title="{{.Day}}: {{.Val}}"></span>{{end}}</div><div class="spendx">{{range $.SpendBars}}<span>{{.Label}}</span>{{end}}</div></div>{{end}}
{{if .Top}}<div class="sub">Best ads</div><div class="card"><table><tr><th>Ad</th><th class="n">Spend</th><th class="n">CTR</th><th class="n">{{if $.HasROAS}}ROAS{{else}}Cost per click{{end}}</th><th class="n">Results</th></tr>
{{range .Top}}<tr><td>{{.Name}}</td><td class="n">{{money $.Cur .Spend}}</td><td class="n">{{pct .CTR}}</td><td class="n">{{if $.HasROAS}}{{roas .ROAS}}{{else}}{{money $.Cur .CPC}}{{end}}</td><td class="n">{{num .Results}}</td></tr>{{end}}</table></div>{{end}}
{{if or .Waste .Fatigued}}<div class="grid g2" style="margin-top:12px">
{{if .Waste}}<div class="card col-bad"><h3>Spent with little to show</h3>{{range .Waste}}<div class="find"><b>{{.Name}}</b><br><span class="small mute">{{money $.Cur .Spend}} spent · CTR {{pct .CTR}}</span></div>{{end}}</div>{{end}}
{{if .Fatigued}}<div class="card col-bad"><h3>Shown too often</h3>{{range .Fatigued}}<div class="find"><b>{{.Name}}</b><br><span class="small mute">Frequency {{num .Freq}} · CTR {{pct .CTR}}</span></div>{{end}}</div>{{end}}</div>{{end}}
{{if $.CampTop}}<div class="sub">Biggest spend <i>· top {{len $.CampTop}}{{if $.CampMore}}; all {{len .Campaigns}} in the appendix{{end}}</i></div><div class="card"><table><tr><th>Campaign</th><th class="n">Spend</th><th class="n">CTR</th><th class="n">{{if $.HasROAS}}ROAS{{else}}Cost per click{{end}}</th></tr>
{{range $.CampTop}}<tr><td>{{.Name}}</td><td class="n">{{money $.Cur .Spend}}</td><td class="n">{{pct .CTR}}</td><td class="n">{{if $.HasROAS}}{{roas .ROAS}}{{else}}{{money $.Cur .CPC}}{{end}}</td></tr>{{end}}</table></div>{{end}}
</section>{{end}}

{{if index .Num "recs"}}<section class="sec major" id="recs"><div class="sechead"><span class="no">{{index .Num "recs"}}</span><h2>Recommendations</h2></div>
<p class="secnote">What to change, in order of priority, and what each change should do.</p>
<div class="card"><table class="recs"><tr><th></th><th>Action</th><th>Priority</th><th>Expected impact</th></tr>
{{range $i, $r := .W.Recommendations}}<tr><td>{{inc $i}}</td><td><b>{{$r.Title}}</b><br><span class="small">{{$r.Detail}}</span></td><td><span class="pill {{$r.Priority}}">{{if $r.Priority}}{{$r.Priority}}{{else}}—{{end}}</span></td><td class="small mute" style="max-width:32ch">{{$r.Impact}}</td></tr>{{end}}</table></div>
</section>{{end}}

{{if index .Num "plan"}}<section class="sec" id="plan"><div class="sechead"><span class="no">{{index .Num "plan"}}</span><h2>30-day plan</h2></div>
<p class="secnote">A week-by-week plan to put the recommendations in place, then measure against this audit.</p>
<div class="grid g4">{{range .W.Plan}}<div class="wk"><h3>{{.Label}}</h3><ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul></div>{{end}}</div>
</section>{{end}}

<section class="sec major" id="appendix"><div class="sechead"><span class="no">A</span><h2>Appendix</h2></div>
<p class="secnote">The full campaign list, how this audit was made, and what the terms mean.</p>
{{with .R.Ads}}{{if $.CampMore}}<div class="sub">All campaigns</div><div class="card"><table><tr><th>Campaign</th><th class="n">Spend</th><th class="n">CTR</th><th class="n">{{if $.HasROAS}}ROAS{{else}}Cost per click{{end}}</th></tr>
{{range .Campaigns}}<tr><td>{{.Name}}</td><td class="n">{{money $.Cur .Spend}}</td><td class="n">{{pct .CTR}}</td><td class="n">{{if $.HasROAS}}{{roas .ROAS}}{{else}}{{money $.Cur .CPC}}{{end}}</td></tr>{{end}}</table></div>{{end}}{{end}}
<div class="sub">Method</div><div class="card small"><p style="margin-top:0">Data: {{.Sources}}{{if .Period}}, {{.Period}}{{end}}. Every number in this report comes from that data; the analysis was written from those numbers.</p>
{{if .Notes}}<ul style="margin:0;padding-left:18px">{{range .Notes}}<li>{{.}}</li>{{end}}</ul>{{end}}</div>
<div class="sub">Definitions</div><div class="card"><dl class="defs">
<dt>Reach</dt><dd>Accounts that saw a post or ad at least once.</dd>
<dt>Views</dt><dd>Times a post or reel was seen, repeats included.</dd>
<dt>Engagement rate</dt><dd>Likes, comments, saves and shares ÷ reach.</dd>
<dt>Skip rate</dt><dd>Share of reel views that swiped away in the first seconds.</dd>
<dt>CTR</dt><dd>Click-through rate: link clicks ÷ impressions.</dd>
<dt>Cost per click</dt><dd>Spend ÷ link clicks.</dd>
<dt>CPM</dt><dd>Cost per 1,000 impressions.</dd>
<dt>Cost per interaction</dt><dd>Spend ÷ likes, comments, saves and shares earned by ads.</dd>
<dt>Frequency</dt><dd>Average times each person saw an ad; above 3 suggests fatigue.</dd>
<dt>ROAS</dt><dd>Return on ad spend: tracked revenue ÷ spend.</dd>
</dl></div>
</section>
<footer>Made by Aftermorphe · Your brand, after the morph.</footer></div></body></html>{{end}}`
