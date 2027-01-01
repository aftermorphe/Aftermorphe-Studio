package httpapi

// The Expenses page: every cost in USD and INR, converted at each day's
// USD→INR rate. Image generations are counted automatically from the
// Generations log; everything else is entered in the Expenses collection.

import (
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

type expItem struct {
	ID       string  `json:"id,omitempty"` // manual expenses only
	Date     string  `json:"date"`
	Title    string  `json:"title"`
	Category string  `json:"category"`
	Vendor   string  `json:"vendor"`
	Client   string  `json:"client,omitempty"`
	Model    string  `json:"model,omitempty"`
	Images   float64 `json:"images,omitempty"`
	Currency string  `json:"currency"` // what it was paid in
	Amount   float64 `json:"amount"`   // in that currency
	USD      float64 `json:"usd"`
	INR      float64 `json:"inr"`
	Rate     float64 `json:"rate"`
	Auto     bool    `json:"auto,omitempty"`   // from the Generations log
	Repeat   string  `json:"repeat,omitempty"` // Monthly or Yearly
}

type expGroup struct {
	Name  string  `json:"name"`
	USD   float64 `json:"usd"`
	INR   float64 `json:"inr"`
	Count int     `json:"count"`
}

func groupBy(items []expItem, key func(expItem) string) []expGroup {
	m := map[string]*expGroup{}
	for _, it := range items {
		k := key(it)
		if k == "" {
			k = "—"
		}
		if m[k] == nil {
			m[k] = &expGroup{Name: k}
		}
		m[k].USD += it.USD
		m[k].INR += it.INR
		m[k].Count++
	}
	out := make([]expGroup, 0, len(m))
	for _, g := range m {
		out = append(out, *g)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].USD > out[j].USD })
	return out
}

var directorRe = regexp.MustCompile(`(\d+) input \+ (\d+) output`)

func parseDay(s string) (time.Time, bool) {
	if len(s) < 10 {
		return time.Time{}, false
	}
	t, err := time.Parse("2006-01-02", s[:10])
	return t, err == nil
}

// occurrences lists the days a manual expense falls on within [from, to].
func occurrences(start time.Time, repeat string, from, to time.Time) []time.Time {
	var out []time.Time
	switch repeat {
	case "Monthly", "Yearly":
		for i := 0; i < 600; i++ {
			var d time.Time
			if repeat == "Monthly" {
				d = start.AddDate(0, i, 0)
				if d.Day() != start.Day() { // 31st in a short month: its last day
					d = time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 0, -1)
				}
			} else {
				d = start.AddDate(i, 0, 0)
			}
			if d.After(to) {
				break
			}
			if !d.Before(from) {
				out = append(out, d)
			}
		}
	default:
		if !start.Before(from) && !start.After(to) {
			out = append(out, start)
		}
	}
	return out
}

func (s *server) expensesGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	now := time.Now().In(ist)
	to, _ := time.Parse("2006-01-02", now.Format("2006-01-02"))
	from := time.Date(to.Year(), to.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -5, 0)
	if v, ok := parseDay(r.URL.Query().Get("from")); ok {
		from = v
	}
	if v, ok := parseDay(r.URL.Query().Get("to")); ok && !v.After(to) {
		to = v
	}
	if from.After(to) {
		from = to
	}
	rates, estimated, fxErr := s.fx.Table(ctx, from, to)
	rateOn := func(d string) float64 {
		if v := rates[d]; v > 0 {
			return v
		}
		return rates[to.Format("2006-01-02")]
	}
	var items []expItem
	dirIn, dirOut, dirRuns := 0, 0, 0
	gens, err := s.listColl(ctx, "gens")
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Couldn't read the Generations log: "+err.Error())
		return
	}
	for _, g := range gens {
		d := str(g["created"])
		day, ok := parseDay(d)
		if !ok || day.Before(from) || day.After(to) {
			continue
		}
		if m := directorRe.FindStringSubmatch(str(g["director"])); m != nil {
			a, _ := strconv.Atoi(m[1])
			b, _ := strconv.Atoi(m[2])
			dirIn, dirOut, dirRuns = dirIn+a, dirOut+b, dirRuns+1
		}
		cost, _ := g["cost"].(float64)
		if cost <= 0 {
			continue
		}
		n, _ := g["images"].(float64)
		k := day.Format("2006-01-02")
		rate := rateOn(k)
		items = append(items, expItem{Date: k, Title: str(g["title"]), Category: "AI & APIs", Vendor: "OpenAI", Client: str(g["client"]),
			Model: strings.TrimSpace(str(g["model"]) + " " + str(g["quality"])), Images: n, Currency: "USD", Amount: cost, USD: cost, INR: cost * rate, Rate: rate, Auto: true})
	}
	// Video shots: Meta and Kling bill per second. Failed jobs aren't counted.
	if shots, err := s.listColl(ctx, "clips"); err == nil {
		for _, c := range shots {
			cost, _ := c["cost"].(float64)
			day, ok := parseDay(str(c["created"]))
			if cost <= 0 || str(c["status"]) == "Failed" || !ok || day.Before(from) || day.After(to) {
				continue
			}
			k := day.Format("2006-01-02")
			rate := rateOn(k)
			secs, _ := c["seconds"].(float64)
			items = append(items, expItem{Date: k, Title: str(c["title"]), Category: "AI & APIs", Vendor: videoVendor(str(c["model"])), Client: str(c["client"]),
				Model: fmt.Sprintf("%s · %.0f s", videoName(str(c["model"])), secs), Currency: "USD", Amount: cost, USD: cost, INR: cost * rate, Rate: rate, Auto: true})
		}
	}
	manual, err := s.listColl(ctx, "expenses")
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Couldn't read Expenses: "+err.Error())
		return
	}
	for _, e := range manual {
		start, ok := parseDay(str(e["date"]))
		amt, _ := e["amount"].(float64)
		if !ok || amt <= 0 {
			continue
		}
		cur := str(e["currency"])
		if cur == "" {
			cur = "INR"
		}
		for _, d := range occurrences(start, str(e["repeat"]), from, to) {
			k := d.Format("2006-01-02")
			rate := rateOn(k)
			it := expItem{ID: str(e["_id"]), Date: k, Title: str(e["title"]), Category: str(e["category"]), Vendor: str(e["vendor"]), Client: str(e["client"]),
				Currency: cur, Amount: amt, Rate: rate}
			if rp := str(e["repeat"]); rp == "Monthly" || rp == "Yearly" {
				it.Repeat = rp
			}
			if cur == "USD" {
				it.USD, it.INR = amt, amt*rate
			} else {
				it.INR, it.USD = amt, amt/rate
			}
			if it.Category == "" {
				it.Category = "Other"
			}
			items = append(items, it)
		}
	}
	sort.Slice(items, func(i, j int) bool {
		if items[i].Date != items[j].Date {
			return items[i].Date > items[j].Date
		}
		return items[i].USD > items[j].USD
	})
	var totUSD, totINR, mtdUSD, mtdINR float64
	month := to.Format("2006-01")
	for _, it := range items {
		totUSD += it.USD
		totINR += it.INR
		if strings.HasPrefix(it.Date, month) {
			mtdUSD += it.USD
			mtdINR += it.INR
		}
	}
	// Every month in range, including empty ones, for the chart.
	months := []expGroup{}
	byMonth := map[string]*expGroup{}
	for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
		months = append(months, expGroup{Name: m.Format("2006-01")})
	}
	for i := range months {
		byMonth[months[i].Name] = &months[i]
	}
	for _, it := range items {
		if g := byMonth[it.Date[:7]]; g != nil {
			g.USD += it.USD
			g.INR += it.INR
			g.Count++
		}
	}
	// Daily totals for the last 30 days of the range.
	daily := []expGroup{}
	for d := to.AddDate(0, 0, -29); !d.After(to); d = d.AddDate(0, 0, 1) {
		if d.Before(from) {
			continue
		}
		daily = append(daily, expGroup{Name: d.Format("2006-01-02")})
	}
	dayIdx := map[string]int{}
	for i, g := range daily {
		dayIdx[g.Name] = i
	}
	for _, it := range items {
		if i, ok := dayIdx[it.Date]; ok {
			daily[i].USD += it.USD
			daily[i].INR += it.INR
			daily[i].Count++
		}
	}
	// Rate history for the chart's tooltip and the "today's rate" figure.
	var rateList []map[string]any
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		rateList = append(rateList, map[string]any{"day": k, "rate": rates[k]})
	}
	days := to.Sub(from).Hours()/24 + 1
	out := map[string]any{
		"from": from.Format("2006-01-02"), "to": to.Format("2006-01-02"),
		"rate": rateOn(to.Format("2006-01-02")), "rates": rateList, "rateEstimated": estimated, "rateSource": "Frankfurter (European Central Bank and other central banks), daily",
		"totals": map[string]float64{"usd": totUSD, "inr": totINR, "mtdUsd": mtdUSD, "mtdInr": mtdINR, "perDayUsd": totUSD / days, "perDayInr": totINR / days},
		"months": months, "daily": daily,
		"byCategory": groupBy(items, func(i expItem) string { return i.Category }),
		"byVendor":   groupBy(items, func(i expItem) string { return i.Vendor }),
		"byClient":   groupBy(items, func(i expItem) string { return i.Client }),
		"byModel":    groupBy(filterExp(items, func(i expItem) bool { return i.Auto }), func(i expItem) string { return i.Model }),
		"director":   map[string]int{"input": dirIn, "output": dirOut, "runs": dirRuns},
		"categories": coll.ExpenseCategories,
		"count":      len(items),
	}
	if len(items) > 600 {
		items = items[:600]
		out["truncated"] = true
	}
	out["items"] = items
	if fxErr != nil {
		out["rateNote"] = "Live rates weren't reachable; the latest known rate was used for missing days."
	}
	writeJSON(w, http.StatusOK, out)
}

func filterExp(items []expItem, keep func(expItem) bool) []expItem {
	var out []expItem
	for _, it := range items {
		if keep(it) {
			out = append(out, it)
		}
	}
	return out
}
