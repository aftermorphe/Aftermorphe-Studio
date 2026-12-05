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
	return out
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
	"num": fmtNum, "money": money, "pct": pctStr, "roas": roasStr, "type": niceType,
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
@media(max-width:760px){.g2,.g3,.g4{grid-template-columns:1fr 1fr}.bar{grid-template-columns:96px minmax(0,1fr) 56px}h2{margin-top:36px}}
@media(max-width:480px){.g2{grid-template-columns:1fr}}
@media print{body{background:#fff}.card,.wk,.rec{break-inside:avoid}.noprint{display:none}}
</style></head><body><div class="wrap">
<div class="top"><span class="brand">AFTERMORPHE</span><span class="chip">Instagram &amp; ads audit</span></div>{{end}}

{{define "foot"}}<footer>Made by Aftermorphe · Your brand, after the morph.</footer></div></body></html>{{end}}

{{define "missing"}}{{template "head" "Not found"}}<h1>Link not found</h1><p class="lead">This audit link isn't valid any more. Ask Aftermorphe for a new one.</p>{{template "foot"}}{{end}}

{{define "intake"}}{{template "head" .Name}}
<h1>{{if .Handle}}@{{.Handle}}{{else}}{{.Client}}{{end}} <span>audit</span></h1>
<p class="lead">{{if .Client}}Hi {{.Client}}, {{else}}Hi, {{end}}let’s look at what’s working on your Instagram and ads, and what to change. Choose one of the two ways to send us your data.</p>
{{if eq .Status "Data in"}}<p class="ok">We have your data{{if .Sources}} ({{.Sources}}){{end}}. Your audit is being prepared; this page will show it when it’s ready.</p>{{end}}
{{if eq .Status "Access given"}}<p class="ok">Thanks, you told us access is shared. We’ll take it from here.</p>{{end}}
<div class="grid g2" style="margin-top:22px">
<section class="card"><span class="chip" style="background:var(--sage)">Recommended</span><h3 style="margin-top:12px">1. Give Aftermorphe read-only access</h3>
<p class="mute small">Takes about 5 minutes in Meta Business Suite. It’s read-only: we can see your insights and ad results, but we can’t post, message or spend. You can remove access at any time from the same screen.</p>
{{if .Business}}<p>Aftermorphe’s Business ID: <code class="id" id="bid">{{.Business}}</code> <button class="btn ghost" style="min-height:36px;padding:0 12px;font-size:13px" type="button" id="copyId">Copy</button></p>{{else}}<p class="err small">Ask Aftermorphe for their Business ID before you start.</p>{{end}}
<ol class="steps">
<li>Open <b>business.facebook.com</b>, then <b>Settings</b> (Business settings).</li>
<li>Under <b>Accounts → Pages</b>, select the Facebook Page linked to your Instagram, choose <b>Assign partner</b>, paste the Business ID, and turn on <b>insights / view performance</b> only.</li>
<li>Under <b>Accounts → Instagram accounts</b>, select your account and do the same.</li>
<li>If you run ads: under <b>Accounts → Ad accounts</b>, select your ad account, choose <b>Assign partner</b> and give <b>View performance</b>.</li>
</ol>
<label class="small mute" for="note">Anything we should know? (optional)</label>
<textarea id="note" rows="2" style="width:100%;border:1px solid var(--line);border-radius:12px;padding:10px;font:inherit;margin:6px 0 10px"></textarea>
<button class="btn" type="button" id="shared">I’ve shared access</button><div id="sharedMsg"></div></section>
<section class="card"><h3>2. Or upload your exports</h3>
<p class="mute small">No access needed: download two CSV files from Meta and upload them here.</p>
<ol class="steps small">
<li><b>Instagram posts:</b> Meta Business Suite → <b>Insights → Content</b> → set the last 90 days → <b>Export data</b> → CSV.</li>
<li><b>Ads</b> (if you run any): Ads Manager → switch the table to <b>Ads</b> → last 90 days → <b>Export → CSV</b>.</li>
</ol>
<form id="up" class="drop"><input type="file" id="files" name="files" accept=".csv,text/csv" multiple required><br><br><button class="btn" type="submit">Upload</button></form>
<div id="upMsg"></div></section></div>
<p class="small mute" style="margin-top:22px">We only use your data to prepare this audit. It stays in Aftermorphe’s private workspace and isn’t shared with anyone else.</p>
<script>
(function(){
 var t={{.Token}};
 function msg(id,ok,text){var e=document.getElementById(id);e.className=ok?'ok':'err';e.textContent=text;}
 var c=document.getElementById('copyId');if(c)c.onclick=function(){navigator.clipboard&&navigator.clipboard.writeText(document.getElementById('bid').textContent).then(function(){c.textContent='Copied'});};
 document.getElementById('shared').onclick=function(){var b=this;b.disabled=true;
  fetch('/a/'+t+'/shared',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({note:document.getElementById('note').value})})
  .then(function(r){return r.json().then(function(j){if(!r.ok)throw new Error(j.error||'Something went wrong');msg('sharedMsg',true,'Thanks! We’ll check access and start your audit.');})})
  .catch(function(e){b.disabled=false;msg('sharedMsg',false,e.message);});};
 document.getElementById('up').onsubmit=function(e){e.preventDefault();var f=document.getElementById('files').files;if(!f.length)return;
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
<div><p>{{if .Hook}}“{{.Hook}}”{{else}}<span class="mute">No caption</span>{{end}}</p><span class="tag">{{type .Type}}</span><span class="tag">{{date .Time}}</span><span class="tag">Reach {{num .Reach}}</span>{{if gt .Views 0.0}}<span class="tag">Views {{num .Views}}</span>{{end}}{{if gt .ER 0.0}}<span class="tag">{{pct .ER}} engagement</span>{{end}}{{if gt .Saves 0.0}}<span class="tag">{{num .Saves}} saves</span>{{end}}{{if gt .Shares 0.0}}<span class="tag">{{num .Shares}} shares</span>{{end}}{{if gt .PaidSpend 0.0}}<span class="tag" style="background:var(--butter)">Boosted {{money .PaidCur .PaidSpend}} · {{num .PaidImpr}} paid impressions{{if gt .PaidInteractions 0.0}} · {{num .PaidInteractions}} paid interactions{{end}}</span>{{end}}</div></div>{{end}}

{{define "report"}}{{template "head" .Name}}
<h1>{{if .Handle}}@{{.Handle}}{{else}}{{.Client}}{{end}} <span>audit</span></h1>
<p class="mute" style="margin:10px 0 0">{{.Byline}}</p>
<p class="lead">{{.W.Headline}}</p><p style="max-width:70ch">{{.W.Summary}}</p>
{{if .KPIs}}<div class="grid g3" style="margin-top:22px">{{template "kpis" .KPIs}}</div>{{end}}
{{if and .HasIG .TotalKPIs}}<h2>The account, last 30 days</h2><p class="small mute" style="margin:-6px 0 12px">Instagram’s account totals. They include activity from ads; reach counts each person once.</p><div class="grid g3">{{template "kpis" .TotalKPIs}}</div>{{end}}

<h2>What’s working</h2><div class="grid g2"><div class="card">{{template "points" .W.Working}}</div>
<div class="card"><h3>What isn’t</h3>{{template "points" .W.NotWorking}}</div></div>

{{if .Formats}}<h2>Formats</h2><div class="grid g2"><div class="card"><h3>Average reach by format</h3>{{template "bars" .Formats}}</div>
<div class="card"><table><tr><th>Format</th><th class="n">Posts</th><th class="n">Saves</th><th class="n">Shares</th><th class="n">Engagement</th></tr>
{{range .FormatRows}}<tr><td>{{type .Type}}</td><td class="n">{{.Count}}</td><td class="n">{{num .AvgSaves}}</td><td class="n">{{num .AvgShares}}</td><td class="n">{{pct .AvgER}}</td></tr>{{end}}</table>
<p class="small mute">Saves and shares are averages per post.</p></div></div>{{end}}

{{if .R.Posts}}<h2>When to post</h2><div class="grid g2"><div class="card"><h3>By day</h3>{{template "bars" .Days}}</div><div class="card"><h3>By time (IST)</h3>{{template "bars" .Hours}}</div></div>
<p class="small mute">Bars show average reach. The highlighted bar is the best slot with at least two posts.</p>{{end}}

{{if .ReelKPIs}}<h2>Reels</h2><div class="grid g4">{{template "kpis" .ReelKPIs}}</div>
<div class="grid g2" style="margin-top:12px"><div class="card">{{template "points" .W.Reels}}</div>{{if .Durations}}<div class="card"><h3>Reach by length</h3>{{template "bars" .Durations}}</div>{{end}}</div>{{end}}

{{if or .HasIG .W.Content}}<h2>Hooks, captions &amp; timing</h2><div class="grid g2">{{if .W.Content}}<div class="card">{{template "points" .W.Content}}</div>{{end}}
{{if .HasIG}}<div class="card"><h3>Caption length</h3>{{template "bars" .CapLen}}<h3 style="margin-top:18px">Hashtags</h3>{{template "bars" .Tags}}<h3 style="margin-top:18px">Call to action</h3>{{template "bars" .CTA}}</div>{{end}}</div>{{end}}

{{if .R.Top}}<h2>Top posts</h2><div class="grid g2"><div class="card"><h3>Reached the most people</h3>{{range .R.Top}}{{template "post" .}}{{end}}</div>
{{if .R.Bottom}}<div class="card"><h3>Reached the fewest</h3>{{range .R.Bottom}}{{template "post" .}}{{end}}</div>{{end}}</div>{{end}}

{{with .R.Ads}}<h2>Ads</h2>{{if .Hidden}}<p class="small mute" style="margin:-6px 0 12px">Only ads promoting {{if $.Handle}}@{{$.Handle}}{{else}}the account’s own{{end}} posts are counted: {{.Hidden}} ad{{if ne .Hidden 1}}s{{end}} for other accounts {{if eq .Hidden 1}}was{{else}}were{{end}} left out.</p>{{end}}{{if not $.AdsInTop}}<div class="grid g3">{{template "kpis" $.AdKPIs}}</div>{{end}}
{{if $.SpendBars}}<div class="card" style="margin-top:12px"><h3>Spend per day</h3><div class="spend">{{range $.SpendBars}}<span style="height:{{.H}}%" title="{{.Day}}: {{.Val}}"></span>{{end}}</div><div class="spendx">{{range $.SpendBars}}<span>{{.Label}}</span>{{end}}</div></div>{{end}}
<div class="grid g2" style="margin-top:12px"><div class="card">{{template "points" $.W.Ads}}</div>
<div class="card"><h3>Campaigns</h3><table><tr><th>Campaign</th><th class="n">Spend</th><th class="n">CTR</th><th class="n">{{if $.HasROAS}}ROAS{{else}}Cost per click{{end}}</th></tr>
{{range .Campaigns}}<tr><td>{{.Name}}</td><td class="n">{{num .Spend}}</td><td class="n">{{pct .CTR}}</td><td class="n">{{if $.HasROAS}}{{roas .ROAS}}{{else}}{{num .CPC}}{{end}}</td></tr>{{end}}</table></div></div>
{{if or .Top .Waste .Fatigued}}<div class="grid g3" style="margin-top:12px">
{{if .Top}}<div class="card"><h3>Best ads</h3>{{range .Top}}<div class="pt"><b>{{.Name}}</b><span class="small mute">{{num .Spend}} spent · CTR {{pct .CTR}} · {{if $.HasROAS}}ROAS {{roas .ROAS}}{{else}}{{num .CPC}} a click{{end}}</span></div>{{end}}</div>{{end}}
{{if .Waste}}<div class="card"><h3>Spent with little to show</h3>{{range .Waste}}<div class="pt"><b>{{.Name}}</b><span class="small mute">{{num .Spend}} spent · CTR {{pct .CTR}}</span></div>{{end}}</div>{{end}}
{{if .Fatigued}}<div class="card"><h3>Shown too often</h3>{{range .Fatigued}}<div class="pt"><b>{{.Name}}</b><span class="small mute">Frequency {{num .Freq}} · CTR {{pct .CTR}}</span></div>{{end}}</div>{{end}}
</div>{{end}}{{end}}

<h2>What to do next</h2><div class="grid">{{range .W.Recommendations}}<div class="rec {{.Priority}}"><span class="pr">{{.Priority}} priority</span><h3 style="margin:4px 0 0">{{.Title}}</h3><p>{{.Detail}}</p>{{if .Impact}}<em>Impact: {{.Impact}}</em>{{end}}</div>{{end}}</div>

{{if .W.Plan}}<h2>Your next 30 days</h2><div class="grid g4">{{range .W.Plan}}<div class="wk"><h3>{{.Label}}</h3><ul>{{range .Items}}<li>{{.}}</li>{{end}}</ul></div>{{end}}</div>{{end}}

<p class="noprint" style="margin-top:34px"><button class="btn ghost" type="button" onclick="window.print()">Save as PDF</button></p>
<footer>Data: {{.Sources}}{{range .Notes}} · {{.}}{{end}}<br>Made by Aftermorphe · Your brand, after the morph.</footer></div></body></html>{{end}}`
