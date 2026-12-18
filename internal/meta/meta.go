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
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/audit"
)

// Client calls the Graph API.
type Client struct {
	Token string // system user access token
	// TokenFunc, when set, supplies the token (Studio's Integrations page);
	// Token is the fallback.
	TokenFunc func() string
	Business  string // Aftermorphe's Business Manager ID
	Version   string // Graph API version, e.g. v25.0
	// DiscoveryIG is one of Studio's own Instagram account IDs, used to read
	// other accounts' public profiles. Empty: the first readable one.
	DiscoveryIG string
	Base        string // empty for graph.facebook.com; tests override
	HTTP        *http.Client
}

// Configured reports whether a token is set.
func (c *Client) Configured() bool { return c != nil && c.token() != "" }

func (c *Client) token() string {
	if c.TokenFunc != nil {
		if t := c.TokenFunc(); t != "" {
			return t
		}
	}
	return c.Token
}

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

// graphPath is what a Graph API path may hold.
var graphPath = regexp.MustCompile(`^[A-Za-z0-9_.\-]+(/[A-Za-z0-9_.\-]+)*$`)

// get calls GET path with params and decodes the JSON reply into out.
func (c *Client) get(ctx context.Context, path string, params url.Values, out any) error {
	return c.do(ctx, http.MethodGet, path, params, out)
}

// post sends params as a form, as the Graph API expects for writes.
func (c *Client) post(ctx context.Context, path string, params url.Values, out any) error {
	return c.do(ctx, http.MethodPost, path, params, out)
}

func (c *Client) do(ctx context.Context, method, path string, params url.Values, out any) error {
	if !c.Configured() {
		return errors.New("Meta isn't connected: paste a system user token in Studio → Integrations → Meta")
	}
	if params == nil {
		params = url.Values{}
	}
	u := path
	var body io.Reader
	if strings.HasPrefix(path, "http") {
		// Absolute URLs are Graph paging links; never send the token elsewhere.
		pu, err := url.Parse(path)
		bu, _ := url.Parse(c.base())
		if err != nil || bu == nil || pu.Scheme != bu.Scheme || pu.Host != bu.Host {
			return errors.New("refusing a Meta request to another host")
		}
		u = pu.String()
	} else {
		// Graph paths are IDs and edges (act_123/insights, me, 1784…/media):
		// nothing that could change the host or climb out of the version.
		path = strings.TrimLeft(path, "/")
		if !graphPath.MatchString(path) || strings.Contains(path, "..") {
			return errors.New("refusing an unexpected Meta path")
		}
		bu, err := url.Parse(c.base())
		if err != nil || bu.Host == "" {
			return errors.New("the Meta address is invalid")
		}
		bu.Path = strings.TrimRight(bu.Path, "/") + "/" + path
		u = bu.String()
		if method == http.MethodGet {
			u += "?" + params.Encode()
		} else {
			body = strings.NewReader(params.Encode())
		}
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	}
	req.Header.Set("Authorization", "Bearer "+c.token())
	hc := c.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 45 * time.Second}
	}
	resp, err := hc.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach Meta: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 16<<20))
	if resp.StatusCode >= 400 {
		var e struct {
			Error struct {
				Message string `json:"message"`
				Code    int    `json:"code"`
				Sub     int    `json:"error_subcode"`
			} `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &Error{Code: e.Error.Code, Subcode: e.Error.Sub, Msg: friendly(e.Error.Code, e.Error.Message, resp.StatusCode)}
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(raw, out)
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
	// Instagram accounts without a Facebook Page, found through the ads that
	// run as them (a few ad accounts, to keep this quick).
	tried := 0
	for _, a := range ads {
		if !a.Ready || tried >= 5 {
			continue
		}
		tried++
		found, _ := c.AdInstagramAccounts(ctx, a.ID)
		for _, g := range found {
			if _, ok := seenIG[g.ID]; !ok {
				seenIG[g.ID] = len(igs)
				igs = append(igs, g)
			}
		}
	}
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
	Children  *struct {
		Data []struct {
			Type  string `json:"media_type"`
			URL   string `json:"media_url"`
			Thumb string `json:"thumbnail_url"`
		} `json:"data"`
	} `json:"children"`
	Likes    *int `json:"like_count"`
	Comments *int `json:"comments_count"`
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
	media, err := all[mediaNode](ctx, c, igID+"/media", url.Values{"fields": {"id,caption,media_type,media_product_type,timestamp,permalink,thumbnail_url,media_url,children{media_type,media_url,thumbnail_url},like_count,comments_count"}, "limit": {"50"}}, 300, func(m mediaNode) bool {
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
		p.Thumb = thumbOf(m)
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

// thumbOf picks a picture for a post: a video's cover, an image itself, or
// for a carousel its own cover or first slide.
func thumbOf(m mediaNode) string {
	if m.Thumb != "" {
		return m.Thumb
	}
	if m.Type != "VIDEO" && m.URL != "" {
		return m.URL // images, and carousels whose first slide is an image
	}
	if m.Children != nil {
		for _, c := range m.Children.Data {
			if c.Thumb != "" {
				return c.Thumb
			}
			if c.Type != "VIDEO" && c.URL != "" {
				return c.URL
			}
		}
	}
	return ""
}

// MediaThumb reads a fresh picture link for one post. Instagram's links
// expire after a few days, so saved reports ask for a new one when shown.
func (c *Client) MediaThumb(ctx context.Context, id string) (string, error) {
	var m mediaNode
	if err := c.get(ctx, id, url.Values{"fields": {"media_type,thumbnail_url,media_url,children{media_type,media_url,thumbnail_url}"}}, &m); err != nil {
		return "", err
	}
	return thumbOf(m), nil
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
				_, _ = fmt.Sscan(a.Value, &f)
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
	creatives, cerr := c.adCreatives(ctx, act)
	if cerr != nil {
		d.Notes = append(d.Notes, "Couldn't read which posts the ads promote, so ads for other accounts can't be left out: "+cerr.Error())
	}
	for _, r := range rows {
		a := audit.AdRow{ID: r.AdID, Name: r.AdName, AdSet: r.AdSet, Campaign: r.Campaign, Spend: f(r.Spend), Impr: f(r.Impr), Reach: f(r.Reach), Frequency: f(r.Freq), Clicks: f(r.Link),
			Purchases: pick(r.Actions, purchase...), Revenue: pick(r.Values, purchase...),
			Likes: sum(r.Actions, "post_reaction", "onsite_conversion.post_net_like"), Comments: sum(r.Actions, "comment"),
			Saves: sum(r.Actions, "onsite_conversion.post_save", "onsite_conversion.post_net_save"), Shares: sum(r.Actions, "post")}
		if a.Clicks < 0 {
			a.Clicks = pick(r.Actions, "link_click")
		}
		if cr, ok := creatives[r.AdID]; ok {
			a.MediaIDs, a.Permalink, a.Thumb, a.IGUser = cr.media(), cr.Creative.Permalink, cr.Creative.Thumb, cr.Creative.IGUser
		}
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
	type dayRow struct {
		AdID  string `json:"ad_id"`
		Day   string `json:"date_start"`
		Spend string `json:"spend"`
		Impr  string `json:"impressions"`
	}
	if days, err := all[dayRow](ctx, c, act+"/insights", url.Values{
		"level": {"ad"}, "time_range": {string(tr)}, "time_increment": {"1"}, "limit": {"500"}, "fields": {"ad_id,spend,impressions"},
	}, 5000, nil); err == nil {
		for _, r := range days {
			d.AdDaily = append(d.AdDaily, audit.AdDay{Day: r.Day, AdID: r.AdID, Spend: max(f(r.Spend), 0), Impr: max(f(r.Impr), 0)})
		}
	}
	return d, nil
}

// sum adds up every action of the given types (Meta reports some under more
// than one name), 0 when none.
func sum(as []action, types ...string) float64 {
	t := 0.0
	for _, a := range as {
		for _, want := range types {
			if a.Type == want {
				var v float64
				_, _ = fmt.Sscan(a.Value, &v)
				t += v
			}
		}
	}
	return t
}

type adNode struct {
	ID       string `json:"id"`
	Creative struct {
		Media     string `json:"effective_instagram_media_id"`
		Source    string `json:"source_instagram_media_id"`
		Permalink string `json:"instagram_permalink_url"`
		Thumb     string `json:"thumbnail_url"`
		IGUser    string `json:"instagram_user_id"`
	} `json:"creative"`
}

func (n adNode) media() []string {
	var ids []string
	for _, id := range []string{n.Creative.Media, n.Creative.Source} {
		if id != "" && (len(ids) == 0 || ids[0] != id) {
			ids = append(ids, id)
		}
	}
	return ids
}

// adCreatives maps each ad in the account to the Instagram post it promotes.
// instagram_user_id isn't offered on every API version, so it is dropped if
// Meta refuses it.
func (c *Client) adCreatives(ctx context.Context, act string) (map[string]adNode, error) {
	fields := "creative{effective_instagram_media_id,source_instagram_media_id,instagram_permalink_url,thumbnail_url,instagram_user_id}"
	nodes, err := all[adNode](ctx, c, act+"/ads", url.Values{"fields": {fields}, "limit": {"100"}}, 1000, nil)
	var me *Error
	if err != nil && errors.As(err, &me) && me.Code == 100 {
		fields = "creative{effective_instagram_media_id,source_instagram_media_id,instagram_permalink_url,thumbnail_url}"
		nodes, err = all[adNode](ctx, c, act+"/ads", url.Values{"fields": {fields}, "limit": {"100"}}, 1000, nil)
	}
	out := make(map[string]adNode, len(nodes))
	for _, n := range nodes {
		out[n.ID] = n
	}
	return out, err
}

// OwnMedia lists the account's posts (id and link only, up to 1,000), to tell
// its ads apart from ads for other accounts in the same ad account.
func (c *Client) OwnMedia(ctx context.Context, igID string) ([]audit.MediaRef, error) {
	return all[audit.MediaRef](ctx, c, igID+"/media", url.Values{"fields": {"id,permalink"}, "limit": {"100"}}, 1000, nil)
}

// AdInstagramAccounts finds the Instagram accounts an ad account's ads run
// as. It works for accounts without a Facebook Page, which Pages-based
// discovery misses: from the ad creatives' instagram_user_id, else from the
// owner of the posts the ads promote. Most-used account first.
func (c *Client) AdInstagramAccounts(ctx context.Context, act string) ([]IGAccount, error) {
	if !strings.HasPrefix(act, "act_") {
		act = "act_" + act
	}
	creatives, err := c.adCreatives(ctx, act)
	if err != nil && len(creatives) == 0 {
		return nil, err
	}
	count := map[string]int{}
	tried := 0
	for _, n := range creatives {
		id := n.Creative.IGUser
		if id == "" && tried < 10 {
			if m := n.media(); len(m) > 0 {
				tried++
				var owner struct {
					Owner struct {
						ID string `json:"id"`
					} `json:"owner"`
				}
				if c.get(ctx, m[0], url.Values{"fields": {"owner"}}, &owner) == nil {
					id = owner.Owner.ID
				}
			}
		}
		if id != "" {
			count[id]++
		}
	}
	ids := make([]string, 0, len(count))
	for id := range count {
		ids = append(ids, id)
	}
	sort.Slice(ids, func(i, j int) bool { return count[ids[i]] > count[ids[j]] })
	var out []IGAccount
	for _, id := range ids {
		var u struct {
			Username string `json:"username"`
		}
		if c.get(ctx, id, url.Values{"fields": {"username"}}, &u) != nil || u.Username == "" {
			continue // not readable by Studio's token
		}
		out = append(out, IGAccount{ID: id, Username: u.Username, Page: "found through ad account " + act, Ready: true})
	}
	return out, nil
}

// Username reads an Instagram account's username, when Studio's token can.
func (c *Client) Username(ctx context.Context, igID string) (string, error) {
	var u struct {
		Username string `json:"username"`
	}
	if err := c.get(ctx, igID, url.Values{"fields": {"username"}}, &u); err != nil {
		return "", err
	}
	return u.Username, nil
}

// ---- public preview (Business Discovery) ----

// Discover reads another Instagram professional account's public profile
// and recent posts (likes, comments, and views where Meta gives them)
// through Business Discovery. It runs as one of Studio's own Instagram
// accounts (via) and needs no permission from the account looked up.
// Reach, saves, shares and ads stay unknown until the client connects.
func (c *Client) Discover(ctx context.Context, via, username string) (audit.Dataset, error) {
	username = strings.TrimPrefix(strings.TrimSpace(username), "@")
	d := audit.Dataset{Sources: []string{"Instagram public profile"}, Pulled: time.Now()}
	if via == "" || username == "" {
		return d, errors.New("public preview needs one of Studio's Instagram accounts and the client's username")
	}
	media := "media.limit(50){id,caption,like_count,comments_count,view_count,media_type,media_product_type,timestamp,permalink,media_url,thumbnail_url}"
	fields := func(m string) string {
		return "business_discovery.username(" + username + "){id,username,name,biography,followers_count,follows_count,media_count,profile_picture_url,website," + m + "}"
	}
	var out struct {
		BD struct {
			ID        string  `json:"id"`
			Username  string  `json:"username"`
			Name      string  `json:"name"`
			Bio       string  `json:"biography"`
			Followers float64 `json:"followers_count"`
			Follows   float64 `json:"follows_count"`
			Media     float64 `json:"media_count"`
			Picture   string  `json:"profile_picture_url"`
			Website   string  `json:"website"`
			Posts     struct {
				Data []struct {
					mediaNode
					Views *float64 `json:"view_count"`
				} `json:"data"`
			} `json:"media"`
		} `json:"business_discovery"`
	}
	err := c.get(ctx, via, url.Values{"fields": {fields(media)}}, &out)
	var me *Error
	if err != nil && errors.As(err, &me) && me.Code == 100 && !strings.Contains(strings.ToLower(me.Msg), "username") {
		// view_count isn't offered on every API version: ask without it.
		err = c.get(ctx, via, url.Values{"fields": {fields(strings.Replace(media, "view_count,", "", 1))}}, &out)
	}
	if err != nil {
		if errors.As(err, &me) && (me.Code == 110 || me.Code == 100) {
			return d, fmt.Errorf("couldn't find @%s: it has to be a public Instagram business or creator account", username)
		}
		return d, err
	}
	b := out.BD
	d.Account = audit.Account{ID: b.ID, Username: b.Username, Name: b.Name, Bio: b.Bio, Followers: b.Followers, Following: b.Follows, Media: b.Media, Picture: b.Picture, Website: b.Website}
	for _, m := range b.Posts.Data {
		t, _ := time.Parse(metaTime, m.Timestamp)
		p := audit.Post{ID: m.ID, Caption: m.Caption, Permalink: m.Permalink, Time: t, Type: mediaType(m.mediaNode), Thumb: thumbOf(m.mediaNode),
			Views: -1, Reach: -1, Likes: -1, Comments: -1, Saves: -1, Shares: -1, Follows: -1, AvgWatchSec: -1, SkipRate: -1, DurationSec: -1}
		if m.Likes != nil {
			p.Likes = float64(*m.Likes)
		}
		if m.Comments != nil {
			p.Comments = float64(*m.Comments)
		}
		if m.Views != nil {
			p.Views = *m.Views
		}
		d.Posts = append(d.Posts, p)
	}
	d.Notes = append(d.Notes, "Public profile only: likes, comments and views. Reach, saves, shares, reel watch time and ads need read-only access.")
	return d, nil
}

// ---- access requests and assignment ----

// RequestAdAccount asks the ad account's owner for read-only (ANALYZE)
// access for Studio's business. The owner gets a request to approve in
// Business Suite. Meta limits who may call this; a refusal comes back as an
// error so the client can share access by hand instead.
func (c *Client) RequestAdAccount(ctx context.Context, act string) error {
	if c.Business == "" {
		return errors.New("META_BUSINESS_ID isn't set")
	}
	act = strings.TrimSpace(act)
	if !strings.HasPrefix(act, "act_") {
		act = "act_" + act
	}
	return c.post(ctx, c.Business+"/client_ad_accounts", url.Values{"adaccount_id": {act}, "permitted_tasks": {`["ANALYZE"]`}}, nil)
}

// RequestPage asks a Facebook Page's owner for read-only (ANALYZE) access.
func (c *Client) RequestPage(ctx context.Context, pageID string) error {
	if c.Business == "" {
		return errors.New("META_BUSINESS_ID isn't set")
	}
	return c.post(ctx, c.Business+"/client_pages", url.Values{"page_id": {strings.TrimSpace(pageID)}, "permitted_tasks": {`["ANALYZE"]`}}, nil)
}

// ClientAsset is an ad account, Page or Instagram account another business
// has shared with Studio's business.
type ClientAsset struct {
	Kind     string `json:"kind"` // ad_account, page, instagram
	ID       string `json:"id"`   // asset id (act_… for ad accounts)
	Name     string `json:"name"`
	Username string `json:"username,omitempty"` // Instagram only
	Pending  bool   `json:"pending,omitempty"`  // requested, not approved yet
}

// ClientAssets lists what clients have shared with Studio's business, and
// ad account requests still waiting for approval.
func (c *Client) ClientAssets(ctx context.Context) ([]ClientAsset, error) {
	if c.Business == "" {
		return nil, errors.New("META_BUSINESS_ID isn't set")
	}
	type node struct {
		ID       string `json:"id"`
		Name     string `json:"name"`
		Username string `json:"username"`
	}
	var out []ClientAsset
	var firstErr error
	for _, e := range []struct{ edge, kind, fields string }{
		{"client_ad_accounts", "ad_account", "id,name"},
		{"client_pages", "page", "id,name"},
		{"client_instagram_assets", "instagram", "id,username,name"},
		{"pending_client_ad_accounts", "ad_account", "id,name"},
	} {
		ns, err := all[node](ctx, c, c.Business+"/"+e.edge, url.Values{"fields": {e.fields}, "limit": {"100"}}, 1000, nil)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, n := range ns {
			id := n.ID
			if e.kind == "ad_account" && !strings.HasPrefix(id, "act_") {
				id = "act_" + id
			}
			out = append(out, ClientAsset{Kind: e.kind, ID: id, Name: n.Name, Username: n.Username, Pending: e.edge == "pending_client_ad_accounts"})
		}
	}
	if len(out) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return out, nil
}

// Readable reports whether Studio's token can read an object now (an ad
// account or Instagram account assigned to its system user).
func (c *Client) Readable(ctx context.Context, id string) bool {
	var x struct {
		ID string `json:"id"`
	}
	return c.get(ctx, id, url.Values{"fields": {"id"}}, &x) == nil && x.ID != ""
}

// SystemUserID is the system user behind Studio's token.
func (c *Client) SystemUserID(ctx context.Context) (string, error) {
	var me struct {
		ID string `json:"id"`
	}
	if err := c.get(ctx, "me", url.Values{"fields": {"id"}}, &me); err != nil {
		return "", err
	}
	return me.ID, nil
}

// Assign gives Studio's system user read-only (ANALYZE) access to a shared
// asset, so its token can read it. Meta only lets an admin (or an admin
// system user) do this; a refusal says so.
func (c *Client) Assign(ctx context.Context, a ClientAsset, userID string) error {
	v := url.Values{"user": {userID}, "tasks": {`["ANALYZE"]`}}
	if a.Kind == "ad_account" {
		v.Set("business", c.Business)
	}
	err := c.post(ctx, a.ID+"/assigned_users", v, nil)
	var me *Error
	if err != nil && errors.As(err, &me) && (me.Code == 200 || me.Code == 10 || me.Code == 3) {
		return fmt.Errorf("Studio's system user isn't allowed to assign accounts to itself: in Business Settings → System users, give it the Admin role (or assign %s by hand): %w", a.Name, err)
	}
	return err
}

// DayStat is one day of account insights (-1 when Meta gave no value).
type DayStat struct {
	Day     string  `json:"day"` // YYYY-MM-DD, as Meta counts days (Pacific time)
	Reach   float64 `json:"reach"`
	Follows float64 `json:"follows"` // new followers that day
}

// AccountTotals reads account insights summed over [since, until]; Meta
// allows at most 30 days, so longer ranges are clipped to the last 30.
func (c *Client) AccountTotals(ctx context.Context, igID string, since, until time.Time) (map[string]float64, error) {
	if until.Sub(since) > 30*24*time.Hour {
		since = until.Add(-30 * 24 * time.Hour)
	}
	var out struct {
		Data []insightNode `json:"data"`
	}
	err := c.get(ctx, igID+"/insights", url.Values{
		"metric": {"reach,views,accounts_engaged,total_interactions,profile_views,website_clicks,likes,comments,saves,shares,follows_and_unfollows"}, "period": {"day"},
		"metric_type": {"total_value"}, "since": {fmt.Sprint(since.Unix())}, "until": {fmt.Sprint(until.Unix())},
	}, &out)
	if err != nil {
		// Some metrics aren't offered to every account; retry with the core set.
		out.Data = nil
		if err2 := c.get(ctx, igID+"/insights", url.Values{
			"metric": {"reach,views,accounts_engaged,total_interactions,profile_views,website_clicks"}, "period": {"day"},
			"metric_type": {"total_value"}, "since": {fmt.Sprint(since.Unix())}, "until": {fmt.Sprint(until.Unix())},
		}, &out); err2 != nil {
			return nil, err
		}
	}
	t := map[string]float64{}
	for _, n := range out.Data {
		if v := n.value(); v >= 0 {
			t[n.Name] = v
		}
	}
	return t, nil
}

// AccountDaily reads daily reach and new followers for the last `days` days
// (Meta keeps at most 30 days of these).
func (c *Client) AccountDaily(ctx context.Context, igID string, days int) ([]DayStat, error) {
	if days > 30 {
		days = 30
	}
	until := time.Now()
	since := until.AddDate(0, 0, -days)
	byDay := map[string]*DayStat{}
	get := func(d string) *DayStat {
		if byDay[d] == nil {
			byDay[d] = &DayStat{Day: d, Reach: -1, Follows: -1}
		}
		return byDay[d]
	}
	var firstErr error
	for _, metric := range []string{"reach", "follower_count"} {
		var out struct {
			Data []struct {
				Name   string `json:"name"`
				Values []struct {
					Value   float64 `json:"value"`
					EndTime string  `json:"end_time"`
				} `json:"values"`
			} `json:"data"`
		}
		err := c.get(ctx, igID+"/insights", url.Values{"metric": {metric}, "period": {"day"},
			"since": {fmt.Sprint(since.Unix())}, "until": {fmt.Sprint(until.Unix())}}, &out)
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, n := range out.Data {
			for _, v := range n.Values {
				t, err := time.Parse(metaTime, v.EndTime)
				if err != nil {
					continue
				}
				// end_time is the end of the day it covers, in the account's
				// time zone (Pacific: 07:00 or 08:00 UTC); 12 hours back is safely
				// inside that day.
				d := t.UTC().Add(-12 * time.Hour).Format("2006-01-02")
				if metric == "reach" {
					get(d).Reach = v.Value
				} else {
					get(d).Follows = v.Value
				}
			}
		}
	}
	list := make([]DayStat, 0, len(byDay))
	for _, d := range byDay {
		list = append(list, *d)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Day < list[j].Day })
	if len(list) == 0 && firstErr != nil {
		return nil, firstErr
	}
	return list, nil
}
