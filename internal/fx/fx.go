// Package fx gives the USD→INR rate for each day, from Frankfurter's free
// API (api.frankfurter.dev, no key), cached in memory. A day without a rate
// (a gap, or today before the rate is out) uses the closest earlier day.
package fx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Fallback is used only when no rate could be fetched at all.
const Fallback = 92.0

// Rates fetches and caches daily USD→INR rates.
type Rates struct {
	Base string // tests only; default https://api.frankfurter.dev
	HTTP *http.Client

	mu      sync.Mutex
	byDay   map[string]float64
	fetched map[string]time.Time // month (YYYY-MM) -> when it was fetched
}

func (r *Rates) base() string {
	if r.Base != "" {
		return strings.TrimRight(r.Base, "/")
	}
	return "https://api.frankfurter.dev"
}

// load fetches every month touching [from, to] that isn't cached (the
// current month is refreshed every 6 hours).
func (r *Rates) load(ctx context.Context, from, to time.Time) error {
	r.mu.Lock()
	if r.byDay == nil {
		r.byDay, r.fetched = map[string]float64{}, map[string]time.Time{}
	}
	var need []time.Time
	cur := time.Now().Format("2006-01")
	for m := time.Date(from.Year(), from.Month(), 1, 0, 0, 0, 0, time.UTC); !m.After(to); m = m.AddDate(0, 1, 0) {
		k := m.Format("2006-01")
		at, ok := r.fetched[k]
		if !ok || (k == cur && time.Since(at) > 6*time.Hour) {
			need = append(need, m)
		}
	}
	r.mu.Unlock()
	var firstErr error
	for _, m := range need {
		if err := r.fetchMonth(ctx, m); err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return firstErr
}

func (r *Rates) fetchMonth(ctx context.Context, m time.Time) error {
	end := m.AddDate(0, 1, -1)
	if t := time.Now(); end.After(t) {
		end = t
	}
	// Start a week early so the first days of the month have an earlier rate to fall back on.
	q := url.Values{"from": {m.AddDate(0, 0, -7).Format("2006-01-02")}, "to": {end.Format("2006-01-02")}, "base": {"usd"}, "quotes": {"inr"}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.base()+"/v2/rates?"+q.Encode(), nil)
	if err != nil {
		return err
	}
	hc := r.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 10 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("exchange rates: %w", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return fmt.Errorf("exchange rates: %s", res.Status)
	}
	var rows []struct {
		Date  string  `json:"date"`
		Quote string  `json:"quote"`
		Rate  float64 `json:"rate"`
	}
	if err := json.NewDecoder(res.Body).Decode(&rows); err != nil {
		return fmt.Errorf("exchange rates: %w", err)
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, x := range rows {
		if x.Rate > 0 && len(x.Date) >= 10 && (x.Quote == "" || strings.EqualFold(x.Quote, "INR")) {
			r.byDay[x.Date[:10]] = x.Rate
		}
	}
	r.fetched[m.Format("2006-01")] = time.Now()
	return nil
}

// Table returns the rate for every day in [from, to] (dates as YYYY-MM-DD)
// and whether any day had to use the fallback.
func (r *Rates) Table(ctx context.Context, from, to time.Time) (map[string]float64, bool, error) {
	err := r.load(ctx, from.AddDate(0, 0, -7), to)
	r.mu.Lock()
	defer r.mu.Unlock()
	days := make([]string, 0, len(r.byDay))
	for d := range r.byDay {
		days = append(days, d)
	}
	sort.Strings(days)
	out := map[string]float64{}
	estimated := false
	for d := from; !d.After(to); d = d.AddDate(0, 0, 1) {
		k := d.Format("2006-01-02")
		i := sort.SearchStrings(days, k)
		switch {
		case i < len(days) && days[i] == k:
			out[k] = r.byDay[k]
		case i > 0:
			out[k] = r.byDay[days[i-1]] // the closest earlier day
		case len(days) > 0:
			out[k] = r.byDay[days[0]]
		default:
			out[k], estimated = Fallback, true
		}
	}
	return out, estimated, err
}
