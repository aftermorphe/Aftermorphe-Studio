package coll

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestCleanValidates(t *testing.T) {
	s, _ := SpecFor("inv")
	if _, err := s.Clean(Rec{"amount": 10.0}); !errors.Is(err, ErrInvalid) {
		t.Fatal("title is required")
	}
	if _, err := s.Clean(Rec{"number": "A-1", "status": "Lost"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("unknown select option must fail")
	}
	if _, err := s.Clean(Rec{"number": "A-1", "due": "3 Dec"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("bad date must fail")
	}
	r, err := s.Clean(Rec{"number": " A-1 ", "amount": 5000.0, "cur": "INR", "junk": "x", "items": ""})
	if err != nil || r["number"] != "A-1" || r["amount"] != 5000.0 || r["junk"] != nil {
		t.Fatalf("clean: %v %v", r, err)
	}
	w, _ := SpecFor("work")
	if _, err := w.Clean(Rec{"title": "x", "link": "javascript:alert(1)"}); !errors.Is(err, ErrInvalid) {
		t.Fatal("non-https link must fail")
	}
}

func TestStoreCRUDAndSeed(t *testing.T) {
	ctx := context.Background()
	st := NewStore(NewMemBackend(), nil)
	if err := st.Fresh(ctx, "prices", time.Minute); err != nil {
		t.Fatal(err)
	}
	prices, _ := st.List("prices")
	if len(prices) != 19 {
		t.Fatalf("seeded prices = %d", len(prices))
	}
	c, err := st.Create(ctx, "clients", Rec{"name": "Minted Store", "retainer": 40000.0, "cur": "INR", "status": "Active"})
	if err != nil {
		t.Fatal(err)
	}
	id := c["_id"].(string)
	if c["name"] != "Minted Store" || c["retainer"] != 40000.0 {
		t.Fatalf("round trip: %v", c)
	}
	u, err := st.Update(ctx, "clients", id, Rec{"name": "Minted", "status": "Paused"})
	if err != nil || u["status"] != "Paused" || u["retainer"] != nil {
		t.Fatalf("update replaces fields: %v %v", u, err)
	}
	if err := st.Delete(ctx, "clients", id); err != nil {
		t.Fatal(err)
	}
	if list, _ := st.List("clients"); len(list) != 0 {
		t.Fatal("deleted record still listed")
	}
	if _, err := st.Update(ctx, "clients", id, Rec{"name": "x"}); !errors.Is(err, ErrNotFound) {
		t.Fatal("update of deleted record must 404")
	}
	if _, err := st.Create(ctx, "nope", Rec{}); !errors.Is(err, ErrUnknown) {
		t.Fatal("unknown collection")
	}
	tk, _ := st.Create(ctx, "tasks", Rec{"title": "Call Minted", "done": true, "due": "2026-12-04"})
	if tk["done"] != true || tk["due"] != "2026-12-04" {
		t.Fatalf("checkbox/date round trip: %v", tk)
	}
}
