package pptx

import (
	"os"
	"testing"
	"time"
)

func TestSignatureLayouts(t *testing.T) {
	cases := []struct {
		s    Slide
		want string
	}{
		{Slide{Title: "Our approach"}, lDivider},
		{Slide{Title: "Where you are today", Points: []string{"2,400 — Instagram followers", "1.2% — engagement rate", "₹0 — on ads last month"}}, lStats},
		{Slide{Title: "Investment", Points: []string{"Launch — ₹25,000/mo — 8 posts and a content calendar", "Grow — ₹45,000/mo — posts, ads and a monthly report", "Scale — ₹80,000/mo — everything in Grow plus UGC"}}, lPrices},
		{Slide{Title: "Timeline", Points: []string{"Month 1 — Audit and brand kit", "Month 2 — Ads live", "Month 3 — Scale what works"}}, lTimeline},
		{Slide{Title: "What we do", Points: []string{"Content: 8 carousels a month", "Ads: Meta campaigns run weekly", "SEO: 4 articles a month"}}, lCards},
		{Slide{Title: "The big idea", Points: []string{"Make the bakery the neighbourhood's morning ritual."}}, lStatement},
		{Slide{Title: "Deliverables", Points: []string{"8 carousels", "2 UGC ads", "4 SEO articles", "Monthly ads audit", "Weekly report"}}, lList},
	}
	for _, c := range cases {
		if got := kind(c.s, points(c.s.Points)); got != c.want {
			t.Errorf("%q: got %s, want %s", c.s.Title, got, c.want)
		}
	}
}

// Sample is a full proposal; PPTX_OUT=/tmp/x writes it for a visual check.
func TestSignatureSample(t *testing.T) {
	d := Deck{Title: "3-month growth plan for Sunrise Bakery", Label: "Proposal", Subtitle: "Prepared for Sunrise Bakery by Aftermorphe", Footer: "AFTERMORPHE",
		Tagline: "Your brand, after the morph.", Contact: []string{"hello@aftermorphe.com", "+91 98300 00000", "aftermorphe.com"},
		Date: time.Date(2026, 12, 9, 0, 0, 0, 0, time.UTC), Theme: Aftermorphe,
		Slides: []Slide{
			{Title: "Where you are today", Points: []string{"2,400 — Instagram followers, posting twice a month", "1.2% — average engagement rate", "₹0 — spent on ads in the last 90 days"}},
			{Title: "What we heard from you", Points: []string{"Weekday mornings are quiet even though weekends sell out", "Most new customers find you through friends, not online", "You want catering orders from offices nearby", "There's no time in the team to post regularly"}},
			{Title: "Our approach"},
			{Title: "The big idea", Points: []string{"Make Sunrise the neighbourhood's weekday morning ritual, not just a weekend treat."}},
			{Title: "What we'll do", Points: []string{"Content — 8 carousels and 4 reels a month, shot in your kitchen", "Ads — Meta campaigns within 3 km, aimed at weekday breakfast", "Reviews — a simple QR card at the counter to grow Google reviews"}},
			{Title: "Timeline", Points: []string{"Month 1 — Audit, brand kit and the first month of content", "Month 2 — Ads go live; we test three offers", "Month 3 — Scale the winners and launch office catering"}},
			{Title: "Investment", Points: []string{"Launch — ₹25,000/mo — Content and a monthly calendar", "Grow — ₹45,000/mo — Content, ads and a monthly report", "Scale — ₹80,000/mo — Everything in Grow plus UGC ads"}},
			{Title: "Next steps", Points: []string{"Kick-off call this week", "Share access to Instagram and Meta Ads", "Approve the first content calendar", "First posts go live in 10 days", "Monthly review on the first Monday"}},
		},
	}
	b, err := Build(d)
	if err != nil {
		t.Fatal(err)
	}
	if p := os.Getenv("PPTX_OUT"); p != "" {
		os.WriteFile(p+"-signature.pptx", b, 0o644)
		d.Theme = Midnight
		b2, _ := Build(d)
		os.WriteFile(p+"-midnight.pptx", b2, 0o644)
	}
	if n := len(d.signature()); n != 1+1+len(d.Slides)+1 {
		t.Fatalf("slides: %d", n)
	}
}

func TestPreviewMatchesBuild(t *testing.T) {
	d := sample(false)
	pv, err := Preview(d)
	if err != nil {
		t.Fatal(err)
	}
	if len(pv.Slides) != len(d.Slides)+2 || pv.W < 959 || pv.W > 961 {
		t.Fatalf("slides %d, width %v", len(pv.Slides), pv.W)
	}
	found := false
	for _, b := range pv.Slides[0].Boxes {
		for _, p := range b.Paras {
			for _, r := range p.Runs {
				if r.Text == "Growth plan for Sunrise Bakery & Café <Kolkata>" {
					found = true
				}
			}
		}
	}
	if !found {
		t.Fatal("cover title missing from the preview")
	}
}
