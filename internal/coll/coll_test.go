package coll

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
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

// An older Studio made the database with fewer columns: Resolve adds the new
// ones (never a second title column) and leaves existing ones alone.
func TestResolveAddsMissingColumns(t *testing.T) {
	var mu sync.Mutex
	var added map[string]any
	gets := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		switch {
		case strings.HasPrefix(r.URL.Path, "/blocks/"):
			w.Write([]byte(`{"results":[{"id":"db1","type":"child_database","child_database":{"title":"Generations"}}],"has_more":false}`))
		case r.URL.Path == "/databases/db1" && r.Method == "GET":
			gets++
			w.Write([]byte(`{"properties":{"Name":{"type":"title"},"Campaign":{"type":"rich_text"},"Cost (USD)":{"type":"number"}}}`))
		case r.URL.Path == "/databases/db1" && r.Method == "PATCH":
			var b struct{ Properties map[string]any }
			json.NewDecoder(r.Body).Decode(&b)
			added = b.Properties
			w.Write([]byte(`{}`))
		default:
			w.WriteHeader(404)
		}
	}))
	defer srv.Close()
	sp, _ := SpecFor("gens")
	b := &NotionBackend{C: notion.New("tok", srv.URL), Parent: "page"}
	for i := 0; i < 2; i++ {
		if id, err := b.Resolve(context.Background(), sp); err != nil || id != "db1" {
			t.Fatalf("resolve: %q %v", id, err)
		}
	}
	if gets != 1 {
		t.Fatalf("columns should be checked once per run, got %d", gets)
	}
	if added["Creative director skill"] == nil || added["Director tokens"] == nil || added["Prompt"] == nil {
		t.Fatalf("missing columns weren't added: %v", added)
	}
	if added["Campaign"] != nil || added["Cost (USD)"] != nil || added["Round"] != nil {
		t.Fatalf("existing columns and the title must not be sent: %v", added)
	}
}
