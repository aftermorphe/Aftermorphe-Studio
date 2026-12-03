package notion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestQueryAllPaginatesAndRetries(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if r.Header.Get("Notion-Version") == "" || r.Header.Get("Authorization") != "Bearer tok" {
			t.Errorf("missing headers")
		}
		if n == 1 { // first call is rate limited
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		var body map[string]any
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body["start_cursor"] == nil {
			_, _ = w.Write([]byte(`{"results":[{"id":"a"}],"has_more":true,"next_cursor":"c2"}`))
			return
		}
		_, _ = w.Write([]byte(`{"results":[{"id":"b"}],"has_more":false}`))
	}))
	defer srv.Close()
	pages, err := New("tok", srv.URL).QueryAll(context.Background(), "db", nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 || pages[1].ID != "b" {
		t.Fatalf("pages = %+v", pages)
	}
	if atomic.LoadInt32(&calls) != 3 {
		t.Fatalf("calls = %d", calls)
	}
}

func TestAPIErrorAndNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(404)
		_, _ = w.Write([]byte(`{"code":"object_not_found","message":"nope"}`))
	}))
	defer srv.Close()
	_, err := New("t", srv.URL).UpdatePage(context.Background(), "x", nil)
	if !IsNotFound(err) {
		t.Fatalf("err = %v", err)
	}
}

func TestRichTextChunks(t *testing.T) {
	long := make([]rune, 4500)
	for i := range long {
		long[i] = 'a'
	}
	rt := Text(string(long)).(map[string]any)["rich_text"].([]any)
	if len(rt) != 3 {
		t.Fatalf("chunks = %d", len(rt))
	}
}
