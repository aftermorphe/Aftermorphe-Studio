package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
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

// An Instagram account with no Facebook Page, found through the ads that run
// as it, on an ad account shared with another brand.
func TestPagelessInstagramThroughAds(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/v25.0/")
		q := r.URL.Query()
		j := func(v any) { json.NewEncoder(w).Encode(v) }
		switch {
		case p == "me/accounts", strings.HasPrefix(p, "biz/"):
			j(map[string]any{"data": []any{}}) // no Pages at all
		case p == "me/adaccounts":
			j(map[string]any{"data": []any{map[string]any{"id": "act_7", "name": "Shared ads", "currency": "INR"}}})
		case p == "act_7/ads":
			if strings.Contains(q.Get("fields"), "instagram_user_id") { // pretend this API version lacks the field
				w.WriteHeader(400)
				w.Write([]byte(`{"error":{"message":"Tried accessing nonexisting field","code":100}}`))
				return
			}
			j(map[string]any{"data": []any{
				map[string]any{"id": "a1", "creative": map[string]any{"effective_instagram_media_id": "m1", "instagram_permalink_url": "https://www.instagram.com/p/AAA/?igsh=x"}},
				map[string]any{"id": "a2", "creative": map[string]any{"instagram_permalink_url": "https://instagram.com/reel/BBB/"}},
				map[string]any{"id": "a3", "creative": map[string]any{"effective_instagram_media_id": "other1"}},
			}})
		case p == "m1":
			j(map[string]any{"owner": map[string]any{"id": "17841400000000001"}})
		case p == "other1":
			j(map[string]any{"owner": map[string]any{"id": "17841400000000002"}})
		case p == "17841400000000001":
			j(map[string]any{"username": "tallyfield"})
		case p == "17841400000000002":
			w.WriteHeader(400)
			w.Write([]byte(`{"error":{"message":"no permission","code":10}}`)) // the other brand: not readable
		case p == "17841400000000001/media":
			j(map[string]any{"data": []any{map[string]any{"id": "m1", "permalink": "https://www.instagram.com/p/AAA/"}, map[string]any{"id": "m2", "permalink": "https://www.instagram.com/tallyfield/reel/BBB/"}}})
		case p == "act_7":
			j(map[string]any{"currency": "INR"})
		case p == "act_7/insights" && q.Get("time_increment") == "1":
			j(map[string]any{"data": []any{
				map[string]any{"ad_id": "a1", "date_start": "2026-11-01", "spend": "40", "impressions": "4000"},
				map[string]any{"ad_id": "a3", "date_start": "2026-11-01", "spend": "99", "impressions": "9000"},
				map[string]any{"ad_id": "a2", "date_start": "2026-11-03", "spend": "60", "impressions": "6000"},
			}})
		case p == "act_7/insights":
			row := func(id, spend string, acts ...any) map[string]any {
				return map[string]any{"ad_id": id, "ad_name": id, "spend": spend, "impressions": "10000", "inline_link_clicks": "100", "actions": acts}
			}
			a := func(t, v string) any { return map[string]any{"action_type": t, "value": v} }
			j(map[string]any{"data": []any{
				row("a1", "40", a("post_reaction", "30"), a("comment", "2"), a("onsite_conversion.post_save", "5"), a("post", "3")),
				row("a2", "60", a("post_reaction", "10")),
				row("a3", "99"),
			}})
		default:
			w.WriteHeader(404)
			w.Write([]byte(`{"error":{"message":"unknown path ` + p + `","code":803}}`))
		}
	}))
	defer srv.Close()
	c := &Client{Token: "tok", Business: "biz", Base: srv.URL}
	ctx := context.Background()

	igs, _, err := c.Assets(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(igs) != 1 || igs[0].ID != "17841400000000001" || igs[0].Username != "tallyfield" || !igs[0].Ready {
		t.Fatalf("the Page-less account should be found through its ads: %+v", igs)
	}

	d, err := c.Ads(ctx, "act_7", time.Now().AddDate(0, 0, -30), time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Ads) != 3 || len(d.AdDaily) != 3 {
		t.Fatalf("ads %d, days %d", len(d.Ads), len(d.AdDaily))
	}
	a1 := d.Ads[0]
	if a1.Likes != 30 || a1.Comments != 2 || a1.Saves != 5 || a1.Shares != 3 || len(a1.MediaIDs) != 1 || a1.MediaIDs[0] != "m1" {
		t.Fatalf("a1 %+v", a1)
	}
	own, err := c.OwnMedia(ctx, "17841400000000001")
	if err != nil || len(own) != 2 {
		t.Fatalf("own media %v %v", own, err)
	}
	kept, dropped := audit.KeepOwnAds(d.Ads, own)
	if len(kept) != 2 || len(dropped) != 1 || dropped[0] != "a3" {
		t.Fatalf("a1 matches by media id, a2 by link (reel vs /username/reel/), a3 is another brand's: kept %d dropped %v", len(kept), dropped)
	}
}

func TestThumbOf(t *testing.T) {
	var carousel mediaNode
	json.Unmarshal([]byte(`{"media_type":"CAROUSEL_ALBUM","children":{"data":[{"media_type":"VIDEO","thumbnail_url":"https://cdn/v.jpg"},{"media_type":"IMAGE","media_url":"https://cdn/i.jpg"}]}}`), &carousel)
	if got := thumbOf(carousel); got != "https://cdn/v.jpg" {
		t.Fatalf("carousel without its own picture should use its first slide: %q", got)
	}
	for _, c := range []struct {
		m    mediaNode
		want string
	}{
		{mediaNode{Type: "CAROUSEL_ALBUM", URL: "https://cdn/c.jpg"}, "https://cdn/c.jpg"},
		{mediaNode{Type: "VIDEO", URL: "https://cdn/v.mp4", Thumb: "https://cdn/cover.jpg"}, "https://cdn/cover.jpg"},
		{mediaNode{Type: "VIDEO", URL: "https://cdn/v.mp4"}, ""},
		{mediaNode{Type: "IMAGE", URL: "https://cdn/i.jpg"}, "https://cdn/i.jpg"},
	} {
		if got := thumbOf(c.m); got != c.want {
			t.Errorf("%+v: %q, want %q", c.m, got, c.want)
		}
	}
}
