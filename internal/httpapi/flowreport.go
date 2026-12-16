package httpapi

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/flows"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

// sendAdmin emails the admin and reports whether it went (alert doesn't).
func (s *server) sendAdmin(ctx context.Context, subject, body string) error {
	if s.Mailer != nil {
		return s.Mailer.Send(ctx, s.AdminEmail, subject, body)
	}
	if s.Google.Configured() {
		_, err := s.Google.SendEmail(ctx, google.Email{To: []string{s.AdminEmail}, Subject: subject, Body: body, FromName: "Aftermorphe Studio"})
		return err
	}
	return errors.New("no way to send email: connect Gmail or set up SMTP")
}

// flowReport writes a plain-text Instagram and ads summary.
func (s *server) flowReport(ctx context.Context, days int) (text, subject string) {
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	var b strings.Builder
	period := fmt.Sprintf("%s – %s", since.In(ist).Format("2 Jan"), until.In(ist).Format("2 Jan 2006"))
	b.WriteString("Aftermorphe · last " + fmt.Sprint(days) + " days (" + period + ")\n\n")
	if ig := s.Keys.Get("meta", "account"); ig != "" && s.Meta.Configured() {
		t, err := s.Meta.AccountTotals(ctx, ig, since, until)
		b.WriteString("INSTAGRAM\n")
		if err != nil {
			b.WriteString("Couldn't read Instagram: " + err.Error() + "\n")
		} else {
			labels := map[string]string{"reach": "Accounts reached", "views": "Views", "accounts_engaged": "Accounts engaged", "total_interactions": "Interactions",
				"profile_views": "Profile visits", "website_clicks": "Website taps", "likes": "Likes", "comments": "Comments", "saves": "Saves", "shares": "Shares", "follows_and_unfollows": "Net follows"}
			keys := make([]string, 0, len(t))
			for k := range t {
				keys = append(keys, k)
			}
			sort.Strings(keys)
			for _, k := range keys {
				l := labels[k]
				if l == "" {
					l = k
				}
				b.WriteString(fmt.Sprintf("%-18s %s\n", l+":", flows.ValueText(math.Round(t[k]))))
			}
		}
		b.WriteString("\n")
	}
	if act := s.Keys.Get("meta", "adAccount"); act != "" && s.Meta.Configured() {
		preset := map[int]string{7: "7", 14: "14", 30: "30"}[days]
		if preset == "" {
			preset = "7"
		}
		tr, err := s.Meta.Manage(ctx, act, preset)
		b.WriteString("ADS\n")
		if err != nil {
			b.WriteString("Couldn't read ads: " + err.Error() + "\n")
		} else {
			var spend, imp, clk float64
			res := map[string]float64{}
			for _, c := range tr.Campaigns {
				spend, imp, clk = spend+c.Spend, imp+c.Impr, clk+c.Clicks
				if c.Results > 0 {
					res[c.ResultType] += c.Results
				}
			}
			b.WriteString(fmt.Sprintf("Spend:             %s %s\nImpressions:       %s\nLink clicks:       %s\n", tr.Currency, flows.ValueText(math.Round(spend)), flows.ValueText(imp), flows.ValueText(clk)))
			for k, v := range res {
				b.WriteString(fmt.Sprintf("%-18s %s\n", k+":", flows.ValueText(v)))
			}
			type cs struct {
				name  string
				spend float64
			}
			var top []cs
			for _, c := range tr.Campaigns {
				if c.Spend > 0 {
					top = append(top, cs{c.Name, c.Spend})
				}
			}
			sort.Slice(top, func(i, j int) bool { return top[i].spend > top[j].spend })
			if len(top) > 0 {
				b.WriteString("Top campaigns:\n")
				for _, c := range top[:min(3, len(top))] {
					b.WriteString(fmt.Sprintf("  • %s — %s %s\n", c.name, tr.Currency, flows.ValueText(math.Round(c.spend))))
				}
			}
		}
		b.WriteString("\n")
	}
	if !s.Meta.Configured() {
		b.WriteString("Meta isn't connected, so there are no Instagram or ads numbers.\n")
	}
	ls, _ := s.Store.List()
	n := 0
	for _, l := range ls {
		if l.CreatedAt.After(since) {
			n++
		}
	}
	b.WriteString(fmt.Sprintf("LEADS\nNew leads: %d\n", n))
	return b.String(), "Aftermorphe report · " + period
}
