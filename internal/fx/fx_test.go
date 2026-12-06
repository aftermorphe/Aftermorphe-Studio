package fx

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestTableFillsGapsAndCaches(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.URL.Path != "/v2/rates" || r.URL.Query().Get("base") != "usd" || r.URL.Query().Get("quotes") != "inr" {
			t.Errorf("request %s", r.URL)
		}
		w.Write([]byte(`[{"date":"2026-11-27","base":"USD","quote":"INR","rate":92.63},{"date":"2026-11-30","base":"USD","quote":"INR","rate":92.62}]`))
	}))
	defer srv.Close()
	r := &Rates{Base: srv.URL}
	from := time.Date(2026, 11, 27, 0, 0, 0, 0, time.UTC)
	tab, est, err := r.Table(t.Context(), from, from.AddDate(0, 0, 3))
	if err != nil || est {
		t.Fatalf("err %v est %v", err, est)
	}
	if tab["2026-11-27"] != 92.63 || tab["2026-11-28"] != 92.63 || tab["2026-11-29"] != 92.63 || tab["2026-11-30"] != 92.62 {
		t.Fatalf("table %v", tab)
	}
	n := calls
	r.Table(t.Context(), from, from.AddDate(0, 0, 1))
	if calls != n {
		t.Fatal("past months should come from the cache")
	}
}

func TestFallbackWhenUnavailable(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(503) }))
	defer srv.Close()
	r := &Rates{Base: srv.URL}
	d := time.Date(2026, 1, 5, 0, 0, 0, 0, time.UTC)
	tab, est, err := r.Table(t.Context(), d, d)
	if err == nil || !est || tab["2026-01-05"] != Fallback {
		t.Fatalf("fallback: %v %v %v", tab, est, err)
	}
}
