package httpapi

import (
	"bytes"
	"math"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// fakeFX answers Frankfurter's /v2/rates with 90 INR per USD every day.
func fakeFX(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		from, _ := time.Parse("2006-01-02", r.URL.Query().Get("from"))
		to, _ := time.Parse("2006-01-02", r.URL.Query().Get("to"))
		var b bytes.Buffer
		b.WriteString("[")
		for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
			if b.Len() > 1 {
				b.WriteString(",")
			}
			b.WriteString(`{"date":"` + d.Format("2006-01-02") + `","base":"USD","quote":"INR","rate":90}`)
		}
		b.WriteString("]")
		w.Write(b.Bytes())
	}))
	t.Cleanup(srv.Close)
	return srv
}

func near(a, b float64) bool { return math.Abs(a-b) < 0.001 }

func TestExpensesConvertEachDay(t *testing.T) {
	fx := fakeFX(t)
	e := setupWith(t, func(d *Deps) { d.FXBase = fx.URL })
	e.login(t)
	day := time.Now().In(ist).Format("2006-01-02")
	// An image run (USD, automatic) and two manual expenses (INR once, USD monthly).
	for _, rec := range []struct {
		key string
		v   map[string]any
	}{
		{"gens", map[string]any{"title": "Round 1", "model": "gpt-image-1", "quality": "low", "images": 4, "cost": 0.5, "created": day, "director": "gpt-5 · 1200 input + 300 output tokens"}},
		{"expenses", map[string]any{"title": "Domain", "category": "Hosting", "vendor": "GoDaddy", "amount": 900, "currency": "INR", "date": day, "repeat": "Once"}},
		{"expenses", map[string]any{"title": "Claude", "category": "Software", "vendor": "Anthropic", "amount": 20, "currency": "USD", "date": day, "repeat": "Monthly"}},
	} {
		if resp, out := e.do(t, "POST", "/api/c/"+rec.key, rec.v, true); resp.StatusCode != 200 && resp.StatusCode != 201 {
			t.Fatalf("create %s: %d %v", rec.key, resp.StatusCode, out)
		}
	}
	resp, out := e.do(t, "GET", "/api/expenses?from="+day, nil, true)
	if resp.StatusCode != 200 {
		t.Fatalf("expenses %d %v", resp.StatusCode, out)
	}
	tot := out["totals"].(map[string]any)
	// 0.5 + 10 (900/90) + 20 = 30.5 USD; 45 + 900 + 1800 = 2745 INR.
	if !near(tot["usd"].(float64), 30.5) || !near(tot["inr"].(float64), 2745) {
		t.Fatalf("totals %v", tot)
	}
	if out["rate"].(float64) != 90 || len(out["items"].([]any)) != 3 {
		t.Fatalf("rate %v items %v", out["rate"], out["items"])
	}
	if dir := out["director"].(map[string]any); dir["input"].(float64) != 1200 || dir["runs"].(float64) != 1 {
		t.Fatalf("director %v", dir)
	}
}

func TestOccurrencesRepeat(t *testing.T) {
	d := func(s string) time.Time { x, _ := time.Parse("2006-01-02", s); return x }
	got := occurrences(d("2026-01-31"), "Monthly", d("2026-01-01"), d("2026-04-30"))
	want := []string{"2026-01-31", "2026-02-28", "2026-03-31", "2026-04-30"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i].Format("2006-01-02") != want[i] {
			t.Fatalf("got %v", got)
		}
	}
	if n := len(occurrences(d("2025-06-01"), "Once", d("2026-01-01"), d("2026-12-31"))); n != 0 {
		t.Fatal("a one-off before the range shouldn't count")
	}
}

func TestWebsiteHitsAreCountedAndSaved(t *testing.T) {
	fx := fakeFX(t)
	e := setupWith(t, func(d *Deps) { d.FXBase = fx.URL })
	post := func(body string, ua string) {
		req, _ := http.NewRequest("POST", e.srv.URL+"/api/public/hit", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", ua)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 204 {
			t.Fatalf("hit status %d", resp.StatusCode)
		}
	}
	phone := "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) Mobile/15E148"
	// The first hit is also saved to the store straight away; later ones wait
	// in memory, and Analytics adds both together.
	post(`{"k":"view","p":"/","r":"https://l.instagram.com/","v":true,"n":true,"s":true}`, phone)
	post(`{"k":"view","p":"/privacy.html","v":false,"s2":true}`, phone)
	post(`{"k":"time","sec":42}`, phone)
	post(`{"k":"view","p":"/","us":"google","uc":"launch","v":true,"n":false,"s":true}`, "Mozilla/5.0 (Windows NT 10.0) Chrome/120")
	post(`{"k":"view","p":"/"}`, "Googlebot/2.1") // not counted
	e.login(t)
	resp, out := e.do(t, "GET", "/api/analytics?days=7", nil, true)
	if resp.StatusCode != 200 {
		t.Fatalf("analytics %d", resp.StatusCode)
	}
	w := out["website"].(map[string]any)
	tot := w["totals"].(map[string]any)
	if tot["views"].(float64) != 3 || tot["visitors"].(float64) != 2 || tot["sessions"].(float64) != 2 || tot["newVisitors"].(float64) != 1 {
		t.Fatalf("totals %v", tot)
	}
	if tot["bounceRate"].(float64) != 0.5 || tot["avgTimeSec"].(float64) != 42 {
		t.Fatalf("bounce/time %v", tot)
	}
	src := map[string]float64{}
	for _, x := range w["sources"].([]any) {
		m := x.(map[string]any)
		src[m["name"].(string)] = m["value"].(float64)
	}
	if src["Instagram"] != 1 || src["google"] != 1 {
		t.Fatalf("sources %v", src)
	}
	pages := w["pages"].([]any)
	if pages[0].(map[string]any)["name"] != "/" || len(pages) != 2 {
		t.Fatalf("pages %v", pages)
	}
	// Instagram and ads report that they need connecting; the page still works.
	if out["instagram"].(map[string]any)["configured"] != false || out["ads"].(map[string]any)["configured"] != false {
		t.Fatal("meta sections should say they need connecting")
	}
	if out["summary"].(map[string]any)["visitors"].(float64) != 2 {
		t.Fatalf("summary %v", out["summary"])
	}
}

func TestWebDayHelpers(t *testing.T) {
	day := &webDay{Views: 2, Pages: map[string]float64{"/": 2}}
	day.add(&webDay{Views: 1, Pages: map[string]float64{"/": 1, "/privacy": 1}})
	if day.Views != 3 || day.Pages["/"] != 3 || day.Pages["/privacy"] != 1 {
		t.Fatalf("add %+v", day)
	}
	if src, ok := sourceOf("", "https://www.aftermorphe.com/x", "aftermorphe.com"); ok || src != "" {
		t.Fatal("own site isn't a source")
	}
	if src, _ := sourceOf("", "", "aftermorphe.com"); src != "Direct" {
		t.Fatal("no referrer is Direct")
	}
	if cleanPath("/index.html?x=1") != "/" || cleanPath("/privacy.html") != "/privacy" {
		t.Fatal("cleanPath")
	}
}
