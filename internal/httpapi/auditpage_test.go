package httpapi

import (
	"bytes"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

// An audit with ads but no Instagram posts must not show empty Instagram
// cards, a bare "@" title or a doubled separator in the byline.
func TestReportAdsOnly(t *testing.T) {
	since := time.Date(2026, 9, 6, 0, 0, 0, 0, ist)
	r := audit.Report{From: since, To: since.AddDate(0, 0, 90), Sources: []string{"Ads API"},
		Ads: &audit.AdsReport{Currency: "INR", Ads: 31, Spend: 16677.56, Impr: 1906398, Reach: 1555069, Clicks: 26933, CTR: 1.41, CPC: 0.62, CPM: 8.75,
			Campaigns: []audit.AdCard{{Name: "Timex René Tank", Spend: 367.88, CTR: 4.96, CPC: 0.3}}}}
	w := &audit.Writeup{Headline: "Back the winners", Summary: "Ads only.", Made: since.AddDate(0, 0, 90)}
	rec := coll.Rec{"client": "Tallyfield", "handle": "@tallyfield"}

	var b bytes.Buffer
	if err := auditTmpl.ExecuteTemplate(&b, "report", reportPage(rec, auditView{Report: r, Writeup: w})); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	if os.Getenv("AUDIT_PAGE_OUT") != "" {
		os.WriteFile(os.Getenv("AUDIT_PAGE_OUT"), b.Bytes(), 0o644)
	}
	for _, want := range []string{"@tallyfield <span>audit</span>", "6 Sep – 5 Dec 2026", "Executive summary", "Paid performance", "Definitions", "15.6 L", "₹16.7k", "Cost per click"} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q", want)
		}
	}
	for _, bad := range []string{"Followers", "Posts a week", "Caption length", " · · ", `<th class="n">ROAS</th>`, "Return on ad spend</small>", "Account overview"} {
		if strings.Contains(page, bad) {
			t.Errorf("page should not contain %q", bad)
		}
	}
	if n := strings.Count(page, ">Spend</small>"); n != 1 { // in the Paid performance section only
		t.Errorf("ad numbers shown %d times, want once", n)
	}
}

// With Instagram posts the profile cards stay and the ads keep their own row.
func TestReportWithPosts(t *testing.T) {
	r := audit.Report{Posts: 4, PerWeek: 1, AvgReach: 900, Account: audit.Account{Username: "brand", Followers: 1200},
		Ads: &audit.AdsReport{Currency: "INR", Ads: 2, Spend: 1000, Purchases: 3, Revenue: 4500, ROAS: 4.5, CPA: 333}}
	var b bytes.Buffer
	if err := auditTmpl.ExecuteTemplate(&b, "report", reportPage(coll.Rec{}, auditView{Report: r, Writeup: &audit.Writeup{}})); err != nil {
		t.Fatal(err)
	}
	page := b.String()
	for _, want := range []string{"Followers", "@brand", "Return on ad spend", "4.50x"} {
		if !strings.Contains(page, want) {
			t.Errorf("page is missing %q", want)
		}
	}
}

func TestProxiedThumbs(t *testing.T) {
	in := []audit.PostCard{{ID: "18113702360609492", Thumb: "https://cdn/old.jpg"}, {ID: "csv-1", Thumb: "https://cdn/x.jpg"}}
	out := proxiedThumbs(in, "tok_1")
	if out[0].Thumb != "/a/tok_1/thumb/18113702360609492" || out[1].Thumb != "https://cdn/x.jpg" {
		t.Fatalf("%+v", out)
	}
	if in[0].Thumb != "https://cdn/old.jpg" {
		t.Fatal("the cached report must not be changed")
	}
}
