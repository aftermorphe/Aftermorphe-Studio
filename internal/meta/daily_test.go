package meta

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAccountDailyAndTotals(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		switch {
		case q.Get("metric_type") == "total_value":
			w.Write([]byte(`{"data":[{"name":"reach","total_value":{"value":1500}},{"name":"profile_views","total_value":{"value":80}}]}`))
		case q.Get("metric") == "reach":
			w.Write([]byte(`{"data":[{"name":"reach","values":[{"value":120,"end_time":"2026-12-03T08:00:00+0000"},{"value":90,"end_time":"2026-12-04T08:00:00+0000"}]}]}`))
		case q.Get("metric") == "follower_count":
			w.Write([]byte(`{"data":[{"name":"follower_count","values":[{"value":3,"end_time":"2026-12-04T08:00:00+0000"}]}]}`))
		default:
			http.Error(w, `{"error":{"message":"bad"}}`, 400)
		}
	}))
	defer srv.Close()
	c := &Client{Token: "tok", Base: srv.URL}
	days, err := c.AccountDaily(t.Context(), "1784", 14)
	if err != nil || len(days) != 2 {
		t.Fatalf("%v %v", days, err)
	}
	// end_time 2026-12-03 08:00 UTC is midnight Pacific: the value is for 2 December.
	if days[0].Day != "2026-12-02" || days[0].Reach != 120 || days[0].Follows != -1 || days[1].Follows != 3 {
		t.Fatalf("%+v", days)
	}
	tot, err := c.AccountTotals(t.Context(), "1784", time.Now().AddDate(0, 0, -7), time.Now())
	if err != nil || tot["reach"] != 1500 || tot["profile_views"] != 80 {
		t.Fatalf("%v %v", tot, err)
	}
}
