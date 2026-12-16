package meta

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

// Node is one campaign, ad set or ad in an ad account, with its delivery
// and the numbers for the chosen period.
type Node struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Level      string  `json:"level"` // campaign, adset or ad
	Status     string  `json:"status"`
	Delivery   string  `json:"delivery"` // effective_status: ACTIVE, PAUSED, CAMPAIGN_PAUSED, …
	Objective  string  `json:"objective,omitempty"`
	CampaignID string  `json:"campaignId,omitempty"`
	AdSetID    string  `json:"adsetId,omitempty"`
	Daily      float64 `json:"daily,omitempty"`    // daily budget in the account currency
	Lifetime   float64 `json:"lifetime,omitempty"` // lifetime budget in the account currency
	Spend      float64 `json:"spend"`
	Impr       float64 `json:"impressions"`
	Clicks     float64 `json:"clicks"`
	CTR        float64 `json:"ctr"`
	Results    float64 `json:"results"`
	ResultType string  `json:"resultType,omitempty"`
	Thumb      string  `json:"thumb,omitempty"`
}

// Tree is an ad account's campaigns, ad sets and ads.
type Tree struct {
	Account   string `json:"account"`
	Name      string `json:"name"`
	Currency  string `json:"currency"`
	Campaigns []Node `json:"campaigns"`
	AdSets    []Node `json:"adsets"`
	Ads       []Node `json:"ads"`
}

// Presets are the periods the manager offers.
var Presets = map[string]string{"today": "today", "7": "last_7d", "14": "last_14d", "30": "last_30d", "90": "last_90d"}

// results picks what an ad delivered, in order of what matters most to a
// client: leads, purchases, conversations, then link clicks.
func results(as []action) (float64, string) {
	for _, r := range []struct {
		label string
		types []string
	}{
		{"Leads", []string{"lead", "onsite_conversion.lead_grouped", "offsite_conversion.fb_pixel_lead"}},
		{"Purchases", []string{"omni_purchase", "purchase", "offsite_conversion.fb_pixel_purchase", "onsite_web_purchase"}},
		{"Conversations", []string{"onsite_conversion.messaging_conversation_started_7d"}},
		{"Link clicks", []string{"link_click"}},
	} {
		if v := sum(as, r.types...); v > 0 {
			return v, r.label
		}
	}
	return 0, ""
}

type insightRow struct {
	Spend   string   `json:"spend"`
	Impr    string   `json:"impressions"`
	Link    string   `json:"inline_link_clicks"`
	CTR     string   `json:"ctr"`
	Actions []action `json:"actions"`
}

type rawNode struct {
	ID         string `json:"id"`
	Name       string `json:"name"`
	Status     string `json:"status"`
	Effective  string `json:"effective_status"`
	Objective  string `json:"objective"`
	CampaignID string `json:"campaign_id"`
	AdSetID    string `json:"adset_id"`
	Daily      string `json:"daily_budget"`
	Lifetime   string `json:"lifetime_budget"`
	Creative   struct {
		Thumb string `json:"thumbnail_url"`
		Image string `json:"image_url"`
	} `json:"creative"`
	Insights struct {
		Data []insightRow `json:"data"`
	} `json:"insights"`
}

func f64(s string) float64 { v, _ := strconv.ParseFloat(s, 64); return v }

// minorUnits is how many of a currency's smallest unit make one: Meta
// reports budgets in the smallest unit (paise, cents), except for a few
// currencies without one.
func minorUnits(cur string) float64 {
	switch strings.ToUpper(cur) {
	case "JPY", "KRW", "VND", "CLP", "ISK", "HUF", "TWD", "PYG", "COP", "CRC":
		return 1
	}
	return 100
}

func (r rawNode) node(level, cur string) Node {
	n := Node{ID: r.ID, Name: r.Name, Level: level, Status: r.Status, Delivery: r.Effective, Objective: r.Objective, CampaignID: r.CampaignID, AdSetID: r.AdSetID}
	u := minorUnits(cur)
	n.Daily, n.Lifetime = f64(r.Daily)/u, f64(r.Lifetime)/u
	if r.Creative.Thumb != "" {
		n.Thumb = r.Creative.Thumb
	} else {
		n.Thumb = r.Creative.Image
	}
	if len(r.Insights.Data) > 0 {
		in := r.Insights.Data[0]
		n.Spend, n.Impr, n.Clicks, n.CTR = f64(in.Spend), f64(in.Impr), f64(in.Link), f64(in.CTR)
		n.Results, n.ResultType = results(in.Actions)
	}
	return n
}

// Manage reads an ad account's campaigns, ad sets and ads with their numbers
// for a period (a key of Presets).
func (c *Client) Manage(ctx context.Context, act, period string) (Tree, error) {
	if act = actPath(act); act == "" {
		return Tree{}, errors.New("that isn't an ad account ID")
	}
	preset, ok := Presets[period]
	if !ok {
		preset = "last_7d"
	}
	t := Tree{Account: act}
	var info struct {
		Name     string `json:"name"`
		Currency string `json:"currency"`
	}
	if err := c.get(ctx, act, url.Values{"fields": {"name,currency"}}, &info); err != nil {
		return t, err
	}
	t.Name, t.Currency = info.Name, info.Currency
	ins := "insights.date_preset(" + preset + "){spend,impressions,inline_link_clicks,ctr,actions}"
	common := "id,name,status,effective_status,"
	for _, lv := range []struct {
		edge, fields, level string
		into                *[]Node
	}{
		{"campaigns", common + "objective,daily_budget,lifetime_budget," + ins, "campaign", &t.Campaigns},
		{"adsets", common + "campaign_id,daily_budget,lifetime_budget," + ins, "adset", &t.AdSets},
		{"ads", common + "campaign_id,adset_id,creative{thumbnail_url,image_url}," + ins, "ad", &t.Ads},
	} {
		rows, err := all[rawNode](ctx, c, act+"/"+lv.edge, url.Values{"fields": {lv.fields}, "limit": {"100"},
			"filtering": {`[{"field":"effective_status","operator":"NOT_IN","value":["DELETED","ARCHIVED"]}]`}}, 500, nil)
		if err != nil {
			return t, err
		}
		for _, r := range rows {
			*lv.into = append(*lv.into, r.node(lv.level, t.Currency))
		}
	}
	return t, nil
}

// owner returns the ad account a campaign, ad set or ad belongs to, and its
// current daily budget in the smallest currency unit (0 when it has none).
func (c *Client) owner(ctx context.Context, id string) (act string, daily int64, err error) {
	var out struct {
		Account string `json:"account_id"`
		Daily   string `json:"daily_budget"`
	}
	if err := c.get(ctx, id, url.Values{"fields": {"account_id,daily_budget"}}, &out); err != nil {
		// Ads have no daily_budget field: ask again without it.
		if err2 := c.get(ctx, id, url.Values{"fields": {"account_id"}}, &out); err2 != nil {
			return "", 0, err
		}
	}
	d, _ := strconv.ParseInt(out.Daily, 10, 64)
	return "act_" + strings.TrimPrefix(out.Account, "act_"), d, nil
}

// actPath turns "act_123" or "123" into a clean ad account path, or ""
// when it isn't a numeric account. Rebuilding it from the number means
// nothing else can reach the request path.
func actPath(act string) string {
	n, err := strconv.ParseInt(strings.TrimPrefix(strings.TrimSpace(act), "act_"), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return "act_" + strconv.FormatInt(n, 10)
}

// idPath is actPath for a campaign, ad set or ad ID.
func idPath(id string) string {
	n, err := strconv.ParseInt(strings.TrimSpace(id), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return strconv.FormatInt(n, 10)
}

// ErrNotInAccount means the item isn't in the ad account the change was
// asked for, so Studio refuses to touch it.
var ErrNotInAccount = errors.New("that item isn't in this ad account")

// SetStatus turns a campaign, ad set or ad on (ACTIVE) or off (PAUSED). It
// checks the item belongs to act first.
func (c *Client) SetStatus(ctx context.Context, act, id, status string) error {
	if id = idPath(id); id == "" || (status != "ACTIVE" && status != "PAUSED") {
		return errors.New("bad item or status")
	}
	own, _, err := c.owner(ctx, id)
	if err != nil {
		return err
	}
	if own != actPath(act) {
		return ErrNotInAccount
	}
	var ok struct {
		Success bool `json:"success"`
	}
	if err := c.post(ctx, id, url.Values{"status": {status}}, &ok); err != nil {
		return err
	}
	if !ok.Success {
		return errors.New("Meta didn't confirm the change")
	}
	return nil
}

// MaxBudgetStep is how far one change may move a daily budget: up to this
// many times the current budget, so a typo can't multiply spend.
const MaxBudgetStep = 5

// SetDailyBudget changes a campaign's or ad set's daily budget (in the
// account currency, e.g. rupees). It must already run on a daily budget, and
// the new one may be at most MaxBudgetStep times the current one.
func (c *Client) SetDailyBudget(ctx context.Context, act, id, currency string, amount float64) error {
	if id = idPath(id); id == "" || amount <= 0 {
		return errors.New("bad item or budget")
	}
	own, cur, err := c.owner(ctx, id)
	if err != nil {
		return err
	}
	if own != actPath(act) {
		return ErrNotInAccount
	}
	if cur <= 0 {
		return errors.New("this one doesn't run on a daily budget; change it in Ads Manager")
	}
	minor := int64(amount*minorUnits(currency) + 0.5)
	if minor > cur*MaxBudgetStep {
		return fmt.Errorf("that's more than %d× the current budget; raise it in steps", MaxBudgetStep)
	}
	var ok struct {
		Success bool `json:"success"`
	}
	if err := c.post(ctx, id, url.Values{"daily_budget": {strconv.FormatInt(minor, 10)}}, &ok); err != nil {
		return err
	}
	if !ok.Success {
		return errors.New("Meta didn't confirm the change")
	}
	return nil
}

// Currency is an ad account's currency code (INR, USD, …).
func (c *Client) Currency(ctx context.Context, act string) (string, error) {
	if act = actPath(act); act == "" {
		return "", errors.New("that isn't an ad account ID")
	}
	var out struct {
		Currency string `json:"currency"`
	}
	err := c.get(ctx, act, url.Values{"fields": {"currency"}}, &out)
	return out.Currency, err
}
