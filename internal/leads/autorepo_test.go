package leads

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
)

// A fake Notion that has a "Leads" database already and lets us create "Activities".
func TestEnsureDatabasesFindsAndCreates(t *testing.T) {
	var created int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == "GET" && strings.HasPrefix(r.URL.Path, "/blocks/page1/children"):
			_, _ = w.Write([]byte(`{"results":[{"id":"aaaa-1111","type":"child_database","child_database":{"title":"Leads"}},{"id":"x","type":"paragraph"}],"has_more":false}`))
		case r.Method == "POST" && r.URL.Path == "/databases":
			atomic.AddInt32(&created, 1)
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if !strings.Contains(mustJSON(body), `"database_id":"aaaa-1111"`) {
				t.Errorf("activities must relate to the existing Leads database: %s", mustJSON(body))
			}
			_, _ = w.Write([]byte(`{"id":"bbbb-2222"}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
	}))
	defer srv.Close()
	l, a, err := EnsureDatabases(context.Background(), notion.New("t", srv.URL), "page1")
	if err != nil || l != "aaaa1111" || a != "bbbb2222" || created != 1 {
		t.Fatalf("got %q %q %v created=%d", l, a, err, created)
	}
}

func mustJSON(v any) string { b, _ := json.Marshal(v); return string(b) }

type countingRepo struct {
	*MemRepo
	lists int32
}

func (c *countingRepo) ListLeads(ctx context.Context, since time.Time) ([]Lead, error) {
	atomic.AddInt32(&c.lists, 1)
	return c.MemRepo.ListLeads(ctx, since)
}

func TestEnsureFreshSyncsOnlyWhenStale(t *testing.T) {
	r := &countingRepo{MemRepo: NewMemRepo()}
	s := NewStore(r, nil)
	ctx := context.Background()
	s.EnsureFresh(ctx, time.Hour) // first load
	s.EnsureFresh(ctx, time.Hour) // fresh: no call
	if r.lists != 1 {
		t.Fatalf("lists = %d", r.lists)
	}
	if _, err := s.List(); err != nil {
		t.Fatal(err)
	}
	s.EnsureFresh(ctx, time.Nanosecond) // stale: syncs again
	if r.lists != 2 {
		t.Fatalf("lists = %d", r.lists)
	}
}
