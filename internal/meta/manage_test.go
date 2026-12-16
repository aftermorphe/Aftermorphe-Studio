package meta

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func fakeManageGraph(t *testing.T, posts *[]string) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		p := r.URL.Path
		j := func(v any) { _ = json.NewEncoder(w).Encode(v) }
		ins := map[string]any{"data": []any{map[string]any{"spend": "120.50", "impressions": "1000", "inline_link_clicks": "40", "ctr": "4.0",
			"actions": []any{map[string]any{"action_type": "link_click", "value": "40"}, map[string]any{"action_type": "lead", "value": "3"}}}}}
		switch {
		case r.Method == http.MethodPost:
			*posts = append(*posts, strings.TrimPrefix(p, "/v25.0/")+" "+r.PostForm.Encode())
			j(map[string]any{"success": true})
		case strings.HasSuffix(p, "/act_1"):
			j(map[string]any{"name": "Aftermorphe", "currency": "INR"})
		case strings.HasSuffix(p, "/act_1/campaigns"):
			j(map[string]any{"data": []any{map[string]any{"id": "11", "name": "Leads Dec", "status": "ACTIVE", "effective_status": "ACTIVE", "objective": "OUTCOME_LEADS", "daily_budget": "50000", "insights": ins}}})
		case strings.HasSuffix(p, "/act_1/adsets"):
			j(map[string]any{"data": []any{map[string]any{"id": "21", "name": "Kolkata 25-40", "status": "ACTIVE", "effective_status": "ACTIVE", "campaign_id": "11"}}})
		case strings.HasSuffix(p, "/act_1/ads"):
			j(map[string]any{"data": []any{map[string]any{"id": "31", "name": "Reel 1", "status": "PAUSED", "effective_status": "PAUSED", "campaign_id": "11", "adset_id": "21", "creative": map[string]any{"thumbnail_url": "https://x/t.jpg"}}}})
		case strings.HasSuffix(p, "/11"), strings.HasSuffix(p, "/21"), strings.HasSuffix(p, "/31"):
			if strings.Contains(r.URL.Query().Get("fields"), "daily_budget") && strings.HasSuffix(p, "/31") {
				w.WriteHeader(400)
				j(map[string]any{"error": map[string]any{"message": "(#100) daily_budget", "code": 100}})
				return
			}
			d := map[string]any{"account_id": "1"}
			if strings.HasSuffix(p, "/11") {
				d["daily_budget"] = "50000"
			}
			j(d)
		case strings.HasSuffix(p, "/99"):
			j(map[string]any{"account_id": "2", "daily_budget": "50000"})
		default:
			w.WriteHeader(404)
			j(map[string]any{"error": map[string]any{"message": "unknown " + p, "code": 100}})
		}
	}))
}

func TestManageTreeAndChanges(t *testing.T) {
	var posts []string
	srv := fakeManageGraph(t, &posts)
	defer srv.Close()
	c := &Client{Base: srv.URL, Token: "t"}
	ctx := context.Background()
	tr, err := c.Manage(ctx, "1", "7")
	if err != nil {
		t.Fatal(err)
	}
	if tr.Currency != "INR" || len(tr.Campaigns) != 1 || len(tr.AdSets) != 1 || len(tr.Ads) != 1 {
		t.Fatalf("tree: %+v", tr)
	}
	cp := tr.Campaigns[0]
	if cp.Daily != 500 || cp.Spend != 120.5 || cp.Results != 3 || cp.ResultType != "Leads" {
		t.Fatalf("campaign: %+v", cp)
	}
	if tr.Ads[0].Thumb != "https://x/t.jpg" || tr.Ads[0].Delivery != "PAUSED" {
		t.Fatalf("ad: %+v", tr.Ads[0])
	}

	if err := c.SetStatus(ctx, "act_1", "31", "ACTIVE"); err != nil {
		t.Fatalf("resume ad: %v", err)
	}
	if err := c.SetStatus(ctx, "act_1", "99", "PAUSED"); err != ErrNotInAccount {
		t.Fatalf("other account: %v", err)
	}
	if err := c.SetStatus(ctx, "act_1", "11", "DELETED"); err == nil {
		t.Fatal("deleting allowed")
	}
	if err := c.SetDailyBudget(ctx, "act_1", "11", "INR", 750); err != nil {
		t.Fatalf("budget: %v", err)
	}
	if err := c.SetDailyBudget(ctx, "act_1", "11", "INR", 2600); err == nil || !strings.Contains(err.Error(), "5×") {
		t.Fatalf("over 5x allowed: %v", err)
	}
	if err := c.SetDailyBudget(ctx, "act_1", "21", "INR", 500); err == nil {
		t.Fatal("budget on an ad set without a daily budget allowed")
	}
	want := []string{"31 status=ACTIVE", "11 daily_budget=75000"}
	if strings.Join(posts, "|") != strings.Join(want, "|") {
		t.Fatalf("posts: %v", posts)
	}
}

func TestAccountAndIDPaths(t *testing.T) {
	for in, want := range map[string]string{"act_123": "act_123", "123": "act_123", " act_0042 ": "act_42", "act_1/../me": "", "me": "", "act_-5": "", "": ""} {
		if got := actPath(in); got != want {
			t.Errorf("actPath(%q) = %q, want %q", in, got, want)
		}
	}
	if idPath("120330000123") != "120330000123" || idPath("12/insights") != "" || idPath("") != "" {
		t.Fatal("idPath")
	}
	c := &Client{Base: "http://127.0.0.1:1", Token: "t"}
	if _, err := c.Manage(context.Background(), "me/accounts", "7"); err == nil || !strings.Contains(err.Error(), "ad account") {
		t.Fatalf("bad account accepted: %v", err)
	}
}
