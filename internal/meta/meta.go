// Package meta reads a client's Instagram and Meta Ads data through Meta's
// official Graph API, using a system user token from Aftermorphe's own
// Business Manager. Clients share their Page, Instagram account and ad
// account with that business as a partner; nothing here can post, spend or
// change anything, and no client password is ever involved.
package meta

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
)

// Client calls the Graph API.
type Client struct {
	Token    string // system user access token
	Business string // Aftermorphe's Business Manager ID
	Version  string // Graph API version, e.g. v25.0
	Base     string // empty for graph.facebook.com; tests override
	HTTP     *http.Client
}

// Configured reports whether a token is set.
func (c *Client) Configured() bool { return c != nil && c.Token != "" }

// Error is a Graph API error, with a plain-language message.
type Error struct {
	Code, Subcode int
	Msg           string
}

func (e *Error) Error() string { return e.Msg }

func (c *Client) base() string {
	b := c.Base
	if b == "" {
		b = "https://graph.facebook.com"
	}
	v := c.Version
	if v == "" {
		v = "v25.0"
	}
	return strings.TrimRight(b, "/") + "/" + v
}

// get calls GET path with params and decodes the JSON reply into out.
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	if !c.Configured() {
		return errors.New("Meta isn't connected: set META_ACCESS_TOKEN (a system user token) on the server")
	}
	u := path
	if !strings.HasPrefix(path, "http") {
		if params == nil {
			params = url.Values{}
		}
		u = c.base() + "/" + strings.TrimLeft(path, "/") + "?" + params.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+c.Token)
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 45 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach Meta: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Error struct {
				Message string `json:"message"`
				Code    int    `json:"code"`
				Sub     int    `json:"error_subcode"`
			} `json:"error"`
		}
		json.Unmarshal(body, &e)
		return &Error{Code: e.Error.Code, Subcode: e.Error.Sub, Msg: friendly(e.Error.Code, e.Error.Message, resp.StatusCode)}
	}
	return json.Unmarshal(body, out)
}

func friendly(code int, msg string, status int) string {
	switch code {
	case 190:
		return "Meta rejected the access token (it may have expired or been revoked). Make a new system user token and update META_ACCESS_TOKEN."
	case 10, 200, 299:
		return "Meta says Studio isn't allowed to read this yet. Check that the client shared it with Aftermorphe and that it's assigned to the Studio system user in Business Settings. (" + msg + ")"
	case 4, 17, 32, 613, 80004:
		return "Meta's rate limit was hit. Wait a few minutes and try again."
	}
	if msg == "" {
		msg = fmt.Sprintf("HTTP %d", status)
	}
	return "Meta: " + msg
}

type page[T any] struct {
	Data   []T `json:"data"`
	Paging struct {
		Next string `json:"next"`
	} `json:"paging"`
}

// all follows paging up to max items.
func all[T any](ctx context.Context, c *Client, path string, params url.Values, max int, stop func(T) bool) ([]T, error) {
	var out []T
	next := ""
	for {
		var p page[T]
		var err error
		if next == "" {
			err = c.get(ctx, path, params, &p)
		} else {
			err = c.get(ctx, next, nil, &p)
		}
		if err != nil {
			return out, err
		}
		for _, x := range p.Data {
			if stop != nil && stop(x) {
				return out, nil
			}
			out = append(out, x)
			if len(out) >= max {
				return out, nil
			}
		}
		if p.Paging.Next == "" {
			return out, nil
		}
		next = p.Paging.Next
	}
}

// ---- what Studio can see ----

// IGAccount is an Instagram account Studio can (or will be able to) read.
type IGAccount struct {
	ID       string `json:"id"`
	Username string `json:"username"`
	Page     string `json:"page"`
	PageID   string `json:"pageId"`
	Ready    bool   `json:"ready"` // assigned to the system user, so readable now
}

// AdAccount is a Meta ad account.
type AdAccount struct {
	ID       string `json:"id"` // act_123
	Name     string `json:"name"`
	Currency string `json:"currency"`
	Ready    bool   `json:"ready"`
}

type pageNode struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	IG   *struct {
		ID       string `json:"id"`
		Username string `json:"username"`
	} `json:"instagram_business_account"`
}

// Assets lists the Instagram and ad accounts Studio can read now (assigned
// to the system user) and, when the business ID is set, those shared with
// Aftermorphe that still need assigning.
func (c *Client) Assets(ctx context.Context) ([]IGAccount, []AdAccount, error) {
	pf := url.Values{"fields": {"name,instagram_business_account{id,username}"}, "limit": {"100"}}
	af := url.Values{"fields": {"name,account_id,currency"}, "limit": {"100"}}
	var igs []IGAccount
	var ads []AdAccount
	seenIG, seenAd := map[string]int{}, map[string]int{}
	addPages := func(ps []pageNode, ready bool) {
		for _, p := range ps {
			if p.IG == nil {
				continue
			}
			if i, ok := seenIG[p.IG.ID]; ok {
				igs[i].Ready = igs[i].Ready || ready
				continue
			}
			seenIG[p.IG.ID] = len(igs)
			igs = append(igs, IGAccount{ID: p.IG.ID, Username: p.IG.Username, Page: p.Name, PageID: p.ID, Ready: ready})
		}
	}
	type adNode struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Currency string `json:"currency"`
	}
	addAds := func(as []adNode, ready bool) {
		for _, a := range as {
			if i, ok := seenAd[a.ID]; ok {
				ads[i].Ready = ads[i].Ready || ready
				continue
			}
			seenAd[a.ID] = len(ads)
			ads = append(ads, AdAccount{ID: a.ID, Name: a.Name, Currency: a.Currency, Ready: ready})
		}
	}
	mine, err := all[pageNode](ctx, c, "me/accounts", pf, 500, nil)
	if err != nil {
		return nil, nil, err
	}
	addPages(mine, true)
	myAds, err := all[adNode](ctx, c, "me/adaccounts", af, 500, nil)
	if err != nil {
		return igs, nil, err
	}
	addAds(myAds, true)
	if c.Business != "" {
		for _, edge := range []string{"client_pages", "owned_pages"} {
			if ps, err := all[pageNode](ctx, c, c.Business+"/"+edge, pf, 500, nil); err == nil {
				addPages(ps, false)
			}
		}
		for _, edge := range []string{"client_ad_accounts", "owned_ad_accounts"} {
			if as, err := all[adNode](ctx, c, c.Business+"/"+edge, af, 500, nil); err == nil {
				addAds(as, false)
			}
		}
	}
	return igs, ads, nil
}

// ---- Instagram ----

type mediaNode struct {
	ID        string `json:"id"`
	Caption   string `json:"caption"`
	Type      string `json:"media_type"`
	Product   string `json:"media_product_type"`
	Timestamp string `json:"timestamp"`
	Permalink string `json:"permalink"`
	Thumb     string `json:"thumbnail_url"`
	URL       string `json:"media_url"`
	Likes     *int   `json:"like_count"`
	Comments  *int   `json:"comments_count"`
}

type insightNode struct {
	Name   string `json:"name"`
	Values []struct {
		Value json.RawMessage `json:"value"`
	} `json:"values"`
	TotalValue *struct {
		Value json.RawMessage `json:"value"`
	} `json:"total_value"`
}

func (n insightNode) value() float64 {
	var raw json.RawMessage
	if n.TotalValue != nil {
		raw = n.TotalValue.Value
	} else if len(n.Values) > 0 {
		raw = n.Values[len(n.Values)-1].Value
	}
	var f float64
	if json.Unmarshal(raw, &f) == nil {
		return f
	}
	return -1
}

const metaTime = "2006-01-02T15:04:05-0700"

// Instagram reads the profile, posts since `since` (up to 300) with their
// insights, and account totals for the last 30 days.
func (c *Client) Instagram(ctx context.Context, igID string, since time.Time) (audit.Dataset, error) {
	d := audit.Dataset{Sources: []string{"Instagram API"}, Pulled: time.Now()}
	var acct struct {
		ID        string  `json:"id"`
		Username  string  `json:"username"`
		Name      string  `json:"name"`
		Bio       string  `json:"biography"`
		Followers float64 `json:"followers_count"`
		Follows   float64 `json:"follows_count"`
		Media     float64 `json:"media_count"`
		Picture   string  `json:"profile_picture_url"`
		Website   string  `json:"website"`
	}
	if err := c.get(ctx, igID, url.Values{"fields": {"id,username,name,biography,followers_count,follows_count,media_count,profile_picture_url,website"}}, &acct); err != nil {
		return d, err
	}
	d.Account = audit.Account{ID: acct.ID, Username: acct.Username, Name: acct.Name, Bio: acct.Bio, Followers: acct.Followers, Following: acct.Follows, Media: acct.Media, Picture: acct.Picture, Website: acct.Website}
	media, err := all[mediaNode](ctx, c, igID+"/media", url.Values{"fields": {"id,caption,media_type,media_product_type,timestamp,permalink,thumbnail_url,media_url,like_count,comments_count"}, "limit": {"50"}}, 300, func(m mediaNode) bool {
		t, _ := time.Parse(metaTime, m.Timestamp)
		return !since.IsZero() && t.Before(since)
	})
	if err != nil {
		return d, err
	}
	posts := make([]audit.Post, len(media))
	var mu sync.Mutex
	failed := 0
	sem := make(chan struct{}, 5)
	var wg sync.WaitGroup
	for i, m := range media {
		t, _ := time.Parse(metaTime, m.Timestamp)
		p := audit.Post{ID: m.ID, Caption: m.Caption, Permalink: m.Permalink, Time: t, Views: -1, Reach: -1, Likes: -1, Comments: -1, Saves: -1, Shares: -1, Follows: -1, AvgWatchSec: -1, SkipRate: -1, DurationSec: -1}
		p.Type = mediaType(m)
		p.Thumb = m.Thumb
		if p.Thumb == "" && m.Type == "IMAGE" {
			p.Thumb = m.URL
		}
		if m.Likes != nil {
			p.Likes = float64(*m.Likes)
		}
		if m.Comments != nil {
			p.Comments = float64(*m.Comments)
		}
		posts[i] = p
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			if !c.mediaInsights(ctx, &posts[i]) {
				mu.Lock()
				failed++
				mu.Unlock()
			}
		}(i)
	}
	wg.Wait()
	d.Posts = posts
	if failed > 0 {
		d.Notes = append(d.Notes, fmt.Sprintf("Insights weren't available for %d of %d posts (Meta returns none for some older posts and for accounts under 100 followers).", failed, len(media)))
	}
	if tot, err := c.accountTotals(ctx, igID); err == nil {
		d.Totals = tot
	} else {
		d.Notes = append(d.Notes, "Account-level totals weren't available: "+err.Error())
	}
	return d, nil
}

func mediaType(m mediaNode) string {
	switch {
	case m.Product == "REELS":
		return "REEL"
	case m.Type == "CAROUSEL_ALBUM":
		return "CAROUSEL"
	case m.Type == "VIDEO":
		return "VIDEO"
	}
	return "IMAGE"
}

// mediaInsights fills a post's metrics. Metric sets differ by format and
// change over time, so it falls back to a smaller set when Meta refuses.
func (c *Client) mediaInsights(ctx context.Context, p *audit.Post) bool {
	sets := []string{"views,reach,saved,shares,likes,comments,total_interactions,follows", "views,reach,saved,shares", "reach"}
	if p.Type == "REEL" {
		sets = []string{"views,reach,saved,shares,likes,comments,total_interactions,ig_reels_avg_watch_time,reels_skip_rate", "views,reach,saved,shares,ig_reels_avg_watch_time", "views,reach,saved,shares", "reach"}
	}
	for _, m := range sets {
		var out struct {
			Data []insightNode `json:"data"`
		}
		if err := c.get(ctx, p.ID+"/insights", url.Values{"metric": {m}}, &out); err != nil {
			var me *Error
			if errors.As(err, &me) && me.Code == 100 {
				continue // a metric isn't supported for this post; try fewer
			}
			return false
		}
		for _, n := range out.Data {
			v := n.value()
			switch n.Name {
			case "views", "plays":
				p.Views = v
			case "reach":
				p.Reach = v
			case "saved":
				p.Saves = v
			case "shares":
				p.Shares = v
			case "likes":
				p.Likes = v
			case "comments":
				p.Comments = v
			case "follows":
				p.Follows = v
			case "ig_reels_avg_watch_time":
				if v >= 0 {
					p.AvgWatchSec = v / 1000 // milliseconds
				}
			case "reels_skip_rate":
				p.SkipRate = v
			}
		}
		return true
	}
	return false
}

func (c *Client) accountTotals(ctx context.Context, igID string) (map[string]float64, error) {
	until := time.Now()
	since := until.AddDate(0, 0, -30)
	var out struct {
		Data []insightNode `json:"data"`
	}
	err := c.get(ctx, igID+"/insights", url.Values{
		"metric": {"reach,views,accounts_engaged,total_interactions,profile_views,website_clicks"}, "period": {"day"},
		"metric_type": {"total_value"}, "since": {fmt.Sprint(since.Unix())}, "until": {fmt.Sprint(until.Unix())},
	}, &out)
	if err != nil {
		return nil, err
	}
	t := map[string]float64{}
	for _, n := range out.Data {
		if v := n.value(); v >= 0 {
			t[n.Name+"_30d"] = v
		}
	}
	return t, nil
}

// ---- Ads ----

type action struct {
	Type  string `json:"action_type"`
	Value string `json:"value"`
}

func pick(as []action, types ...string) float64 {
	for _, t := range types {
		for _, a := range as {
			if a.Type == t {
				var f float64
				fmt.Sscan(a.Value, &f)
				return f
			}
		}
	}
	return -1
}

func f(s string) float64 {
	if s == "" {
		return -1
	}
	var v float64
	if _, err := fmt.Sscan(s, &v); err != nil {
		return -1
	}
	return v
}

// Ads reads ad-level results for the ad account between since and until.
func (c *Client) Ads(ctx context.Context, act string, since, until time.Time) (audit.Dataset, error) {
	if !strings.HasPrefix(act, "act_") {
		act = "act_" + act
	}
	d := audit.Dataset{Sources: []string{"Ads API"}, Pulled: time.Now(), AdAcct: act}
	var info struct {
		Currency string `json:"currency"`
	}
	if err := c.get(ctx, act, url.Values{"fields": {"currency,name"}}, &info); err != nil {
		return d, err
	}
	d.Currency = info.Currency
	tr, _ := json.Marshal(map[string]string{"since": since.Format("2006-01-02"), "until": until.Format("2006-01-02")})
	type raw struct {
		AdID     string   `json:"ad_id"`
		AdName   string   `json:"ad_name"`
		AdSet    string   `json:"adset_name"`
		Campaign string   `json:"campaign_name"`
		Spend    string   `json:"spend"`
		Impr     string   `json:"impressions"`
		Reach    string   `json:"reach"`
		Freq     string   `json:"frequency"`
		Link     string   `json:"inline_link_clicks"`
		Actions  []action `json:"actions"`
		Values   []action `json:"action_values"`
	}
	rows, err := all[raw](ctx, c, act+"/insights", url.Values{
		"level": {"ad"}, "time_range": {string(tr)}, "limit": {"200"},
		"fields": {"ad_id,ad_name,adset_name,campaign_name,spend,impressions,reach,frequency,inline_link_clicks,actions,action_values"},
	}, 2000, nil)
	if err != nil {
		return d, err
	}
	purchase := []string{"omni_purchase", "purchase", "offsite_conversion.fb_pixel_purchase", "onsite_web_purchase"}
	for _, r := range rows {
		a := audit.AdRow{ID: r.AdID, Name: r.AdName, AdSet: r.AdSet, Campaign: r.Campaign, Spend: f(r.Spend), Impr: f(r.Impr), Reach: f(r.Reach), Frequency: f(r.Freq), Clicks: f(r.Link),
			Purchases: pick(r.Actions, purchase...), Revenue: pick(r.Values, purchase...)}
		switch {
		case a.Purchases > 0:
			a.Results, a.ResultType = a.Purchases, "Purchases"
		case pick(r.Actions, "lead", "onsite_conversion.lead_grouped") > 0:
			a.Results, a.ResultType = pick(r.Actions, "lead", "onsite_conversion.lead_grouped"), "Leads"
		case pick(r.Actions, "onsite_conversion.messaging_conversation_started_7d") > 0:
			a.Results, a.ResultType = pick(r.Actions, "onsite_conversion.messaging_conversation_started_7d"), "Conversations"
		default:
			a.Results, a.ResultType = a.Clicks, "Link clicks"
		}
		d.Ads = append(d.Ads, a)
	}
	if len(rows) == 0 {
		d.Notes = append(d.Notes, "The ad account had no ad delivery in the period.")
	}
	return d, nil
}
