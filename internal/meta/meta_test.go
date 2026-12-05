package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func fakeGraph(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer tok" {
			w.WriteHeader(401)
			w.Write([]byte(`{"error":{"message":"bad token","code":190}}`))
			return
		}
		p := strings.TrimPrefix(r.URL.Path, "/v25.0/")
		q := r.URL.Query()
		j := func(v any) { json.NewEncoder(w).Encode(v) }
		switch {
		case p == "me/accounts":
			j(map[string]any{"data": []any{map[string]any{"id": "pg1", "name": "Tallyfield", "instagram_business_account": map[string]any{"id": "ig1", "username": "tallyfield"}}}})
		case p == "me/adaccounts":
			j(map[string]any{"data": []any{map[string]any{"id": "act_9", "name": "Tallyfield ads", "currency": "INR"}}})
		case p == "biz/client_pages":
			j(map[string]any{"data": []any{map[string]any{"id": "pg2", "name": "New client", "instagram_business_account": map[string]any{"id": "ig2", "username": "newclient"}}}})
		case strings.HasPrefix(p, "biz/"):
			j(map[string]any{"data": []any{}})
		case p == "ig1":
			j(map[string]any{"id": "ig1", "username": "tallyfield", "followers_count": 12000})
		case p == "ig1/media":
			now := time.Now().UTC()
			j(map[string]any{"data": []any{
				map[string]any{"id": "m1", "caption": "Reel one", "media_type": "VIDEO", "media_product_type": "REELS", "timestamp": now.Add(-48 * time.Hour).Format(metaTime), "permalink": "https://ig/m1", "like_count": 10},
				map[string]any{"id": "m2", "caption": "Carousel", "media_type": "CAROUSEL_ALBUM", "media_product_type": "FEED", "timestamp": now.Add(-72 * time.Hour).Format(metaTime), "permalink": "https://ig/m2"},
				map[string]any{"id": "old", "caption": "Old", "media_type": "IMAGE", "timestamp": now.AddDate(-1, 0, 0).Format(metaTime)},
			}})
		case p == "m1/insights":
			if strings.Contains(q.Get("metric"), "reels_skip_rate") { // pretend this metric isn't supported yet
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"message":"metric not supported","code":100}}`))
				return
			}
			j(map[string]any{"data": []any{map[string]any{"name": "reach", "values": []any{map[string]any{"value": 900}}}, map[string]any{"name": "ig_reels_avg_watch_time", "values": []any{map[string]any{"value": 6500}}}}})
		case p == "m2/insights":
			j(map[string]any{"data": []any{map[string]any{"name": "reach", "values": []any{map[string]any{"value": 400}}}, map[string]any{"name": "saved", "values": []any{map[string]any{"value": 30}}}}})
		case p == "ig1/insights":
			j(map[string]any{"data": []any{map[string]any{"name": "reach", "total_value": map[string]any{"value": 50000}}}})
		case p == "act_9":
			j(map[string]any{"currency": "INR"})
		case p == "act_9/insights":
			j(map[string]any{"data": []any{map[string]any{"ad_id": "a1", "ad_name": "Video A", "campaign_name": "Sales", "spend": "1000", "impressions": "50000", "inline_link_clicks": "500",
				"actions": []any{map[string]any{"action_type": "omni_purchase", "value": "5"}}, "action_values": []any{map[string]any{"action_type": "omni_purchase", "value": "7500"}}}}})
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"message":"unknown path ` + p + `","code":803}}`))
		}
	}))
}

func TestAssetsInstagramAds(t *testing.T) {
	srv := fakeGraph(t)
	defer srv.Close()
	c := &Client{Token: "tok", Business: "biz", Base: srv.URL}
	igs, ads, err := c.Assets(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(igs) != 2 || !igs[0].Ready || igs[1].Ready || igs[1].Username != "newclient" || len(ads) != 1 || ads[0].ID != "act_9" {
		t.Fatalf("igs %+v ads %+v", igs, ads)
	}
	d, err := c.Instagram(context.Background(), "ig1", time.Now().AddDate(0, 0, -90))
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Posts) != 2 {
		t.Fatalf("posts older than the period must be left out: %d", len(d.Posts))
	}
	if d.Posts[0].Type != "REEL" || d.Posts[0].Reach != 900 || d.Posts[0].AvgWatchSec != 6.5 || d.Posts[0].Likes != 10 {
		t.Fatalf("reel %+v (should fall back when a metric is refused)", d.Posts[0])
	}
	if d.Posts[1].Type != "CAROUSEL" || d.Posts[1].Saves != 30 || d.Account.Followers != 12000 || d.Totals["reach_30d"] != 50000 {
		t.Fatalf("%+v", d)
	}
	a, err := c.Ads(context.Background(), "9", time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(a.Ads) != 1 || a.Ads[0].Purchases != 5 || a.Ads[0].Revenue != 7500 || a.Ads[0].ResultType != "Purchases" || a.Currency != "INR" {
		t.Fatalf("%+v", a)
	}
	bad := &Client{Token: "nope", Base: srv.URL}
	if _, _, err := bad.Assets(context.Background()); err == nil || !strings.Contains(err.Error(), "access token") {
		t.Fatalf("an expired token should explain itself: %v", err)
	}
}
