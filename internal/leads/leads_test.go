package leads

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

func f(v float64) *float64 { return &v }

func TestScoreHotLead(t *testing.T) {
	l := Lead{Name: "A", Budget: f(80000), Currency: "INR", Timeline: "ASAP", Source: "Referral", Decision: "Decision maker",
		Email: "a@b.in", Phone: "9830012345", ActCount: 3, Company: "C", City: "Kolkata", Industry: "Retail store"}
	s := ComputeScore(l)
	if s.Total != 25+20+15+10+10+9+5 {
		t.Fatalf("total = %d", s.Total)
	}
	if Heat(l, s) != "Hot" {
		t.Fatalf("heat = %s", Heat(l, s))
	}
}

func TestScoreUSDAndCaps(t *testing.T) {
	l := Lead{Name: "B", Budget: f(900), Currency: "USD", ActCount: 50}
	s := ComputeScore(l)
	if s.Parts[0].Got != 18 || s.Parts[5].Got != 15 {
		t.Fatalf("budget %d engagement %d", s.Parts[0].Got, s.Parts[5].Got)
	}
	if Heat(Lead{Temp: "Cold"}, Score{Total: 99}) != "Cold" {
		t.Fatal("manual temperature should win")
	}
}

func TestNormalize(t *testing.T) {
	l := Lead{Name: "  Riya  ", Email: " Riya@Example.COM ", Phone: "+91 98300-12345", Service: "Nope", Stage: "Bogus",
		Interests: []string{"SEO", "SEO", "Other"}, Tags: []string{"#diwali", "diwali", ""}, Website: "example.com", Next: "tomorrow"}
	if err := l.Normalize(); err != nil {
		t.Fatal(err)
	}
	if l.Name != "Riya" || l.Email != "riya@example.com" || l.Phone != "+919830012345" || l.Service != "" || l.Stage != "New" ||
		len(l.Interests) != 1 || len(l.Tags) != 1 || l.Website != "https://example.com" || l.Next != "" || l.Currency != "INR" {
		t.Fatalf("unexpected: %+v", l)
	}
	if err := (&Lead{}).Normalize(); !errors.Is(err, ErrInvalid) {
		t.Fatal("name should be required")
	}
	if err := (&Lead{Name: "x", Email: "nope"}).Normalize(); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad email should fail")
	}
	if err := (&Lead{Name: "x", Notes: "password: hunter2"}).Normalize(); !errors.Is(err, ErrInvalid) {
		t.Fatal("passwords must be refused")
	}
}

// The properties we write must read back as the same lead.
func TestNotionRoundTrip(t *testing.T) {
	in := Lead{Name: "Vikram Shah", Role: "Founder", Email: "v@shah.in", Phone: "9890011122", Company: "Shah Interiors",
		Website: "https://shah.in", Industry: "Retail store", City: "Pune", Service: "Website", Interests: []string{"SEO", "Content"},
		Budget: f(90000), Currency: "INR", Timeline: "ASAP", Decision: "Decision maker", Source: "Referral", Stage: "Proposal",
		Consent: true, Goals: "More walk-ins", Next: "2026-12-05", Tags: []string{"pune"}, Notes: "Long note", ActCount: 2,
		StageChanged: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)}
	raw, _ := json.Marshal(ToProps(in))
	var props map[string]json.RawMessage
	_ = json.Unmarshal(raw, &props)
	out := FromPage(notion.Page{ID: "p1", Properties: props, CreatedTime: time.Now()})
	if out.Name != in.Name || out.Email != in.Email || out.Phone != in.Phone || *out.Budget != 90000 || out.Stage != "Proposal" ||
		len(out.Interests) != 2 || !out.Consent || out.Next != in.Next || out.ActCount != 2 || !out.StageChanged.Equal(in.StageChanged) ||
		out.Goals != in.Goals || out.Website != in.Website || out.Industry != in.Industry {
		t.Fatalf("round trip lost data: %+v", out)
	}
	if out.Score.Total == 0 || out.Heat == "" {
		t.Fatal("score should be computed on read")
	}
}

func TestStoreStageChangesAndDuplicates(t *testing.T) {
	ctx := context.Background()
	s := NewStore(NewMemRepo(), nil)
	s.Sync(ctx, true)
	l, err := s.Create(ctx, Lead{Name: "Ananya", Email: "a@roy.in", Phone: "98300 12345"}, "test")
	if err != nil {
		t.Fatal(err)
	}
	if _, dup := s.FindDuplicate("A@ROY.IN", ""); !dup {
		t.Fatal("email duplicate not found")
	}
	if _, dup := s.FindDuplicate("", "+91-9830012345"); !dup {
		t.Fatal("phone duplicate not found")
	}
	l.Stage, l.LostReason = "Lost", "No response"
	up, err := s.Update(ctx, l.ID, l)
	if err != nil {
		t.Fatal(err)
	}
	if up.LostFrom != "New" || up.LostReason != "No response" {
		t.Fatalf("lost from %q reason %q", up.LostFrom, up.LostReason)
	}
	acts, _ := s.Activities(ctx, l.ID)
	if len(acts) != 2 || acts[0].Type != "Stage" {
		t.Fatalf("expected created + stage activities, got %+v", acts)
	}
	if _, err := s.AddActivity(ctx, Activity{LeadID: l.ID, Type: "Call", Text: "Called"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Get(l.ID); got.ActCount != 1 {
		t.Fatalf("activity count = %d", got.ActCount)
	}
	if err := s.Archive(ctx, l.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(l.ID); !errors.Is(err, ErrNotFound) {
		t.Fatal("archived lead should be gone")
	}
}

func TestStoreNotReady(t *testing.T) {
	if _, err := NewStore(NewMemRepo(), nil).List(); !errors.Is(err, ErrNotReady) {
		t.Fatal("list before first sync should report not ready")
	}
}
