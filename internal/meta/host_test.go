package meta

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// Absolute URLs (Graph paging links) must stay on the Graph host, so the
// token is never sent anywhere else.
func TestAbsoluteURLsStayOnGraphHost(t *testing.T) {
	hits := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits++
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	defer srv.Close()
	c := &Client{Base: srv.URL, Token: "t"}
	var out map[string]any
	if err := c.get(context.Background(), srv.URL+"/v25.0/next?after=x", nil, &out); err != nil {
		t.Fatalf("same host refused: %v", err)
	}
	err := c.get(context.Background(), "https://evil.example/steal", nil, &out)
	if err == nil || !strings.Contains(err.Error(), "another host") || hits != 1 {
		t.Fatalf("other host allowed: %v (hits %d)", err, hits)
	}
}
