// Package audit turns a client's Instagram and Meta Ads data into an audit:
// it normalises data from the Graph API or from exported CSV files into one
// Dataset, works out the numbers (Analyze), and holds the written analysis.
package audit

import (
	"sort"
	"time"
)

// Post is one Instagram post, reel or carousel with its metrics. Metrics a
// source didn't provide are -1 so they can be told apart from a real zero.
type Post struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"` // REEL, CAROUSEL, IMAGE, VIDEO
	Caption     string    `json:"caption"`
	Permalink   string    `json:"permalink"`
	Thumb       string    `json:"thumb,omitempty"`
	Time        time.Time `json:"time"`
	Views       float64   `json:"views"`
	Reach       float64   `json:"reach"`
	Likes       float64   `json:"likes"`
	Comments    float64   `json:"comments"`
	Saves       float64   `json:"saves"`
	Shares      float64   `json:"shares"`
	Follows     float64   `json:"follows"`
	AvgWatchSec float64   `json:"avgWatchSec"` // reels only
	SkipRate    float64   `json:"skipRate"`    // reels only, 0-100
	DurationSec float64   `json:"durationSec"`
}

// AdRow is one ad's results over the audit period.
type AdRow struct {
	ID         string  `json:"id"`
	Name       string  `json:"name"`
	Campaign   string  `json:"campaign"`
	AdSet      string  `json:"adSet"`
	Spend      float64 `json:"spend"`
	Impr       float64 `json:"impressions"`
	Reach      float64 `json:"reach"`
	Frequency  float64 `json:"frequency"`
	Clicks     float64 `json:"clicks"` // link clicks when known
	Purchases  float64 `json:"purchases"`
	Revenue    float64 `json:"revenue"`
	Results    float64 `json:"results"`
	ResultType string  `json:"resultType,omitempty"`
}

// Account is the Instagram profile.
type Account struct {
	ID        string  `json:"id"`
	Username  string  `json:"username"`
	Name      string  `json:"name"`
	Bio       string  `json:"bio"`
	Followers float64 `json:"followers"`
	Following float64 `json:"following"`
	Media     float64 `json:"media"`
	Picture   string  `json:"picture,omitempty"`
	Website   string  `json:"website,omitempty"`
}

// Dataset is everything an audit is worked out from.
type Dataset struct {
	Account  Account            `json:"account"`
	Totals   map[string]float64 `json:"totals,omitempty"` // account insights over the period
	Posts    []Post             `json:"posts"`
	Ads      []AdRow            `json:"ads"`
	Currency string             `json:"currency,omitempty"`
	AdAcct   string             `json:"adAccount,omitempty"`
	Sources  []string           `json:"sources"` // "Instagram API", "Ads API", "Instagram export", "Ads export"
	Pulled   time.Time          `json:"pulled"`
	From, To time.Time          `json:"-"`
	Notes    []string           `json:"notes,omitempty"` // problems met while collecting
}

// Merge adds other into d: posts are matched by id (or permalink), ads by id
// (or name), later values win, and sources and notes are combined.
func (d *Dataset) Merge(o Dataset) {
	if o.Account.Username != "" || o.Account.ID != "" {
		if d.Account.Username == "" {
			d.Account = o.Account
		} else if o.Account.Followers > 0 {
			d.Account.Followers = o.Account.Followers
		}
	}
	for k, v := range o.Totals {
		if d.Totals == nil {
			d.Totals = map[string]float64{}
		}
		d.Totals[k] = v
	}
	key := func(p Post) string {
		if p.ID != "" {
			return "id:" + p.ID
		}
		return "pl:" + p.Permalink
	}
	idx := map[string]int{}
	for i, p := range d.Posts {
		idx[key(p)] = i
	}
	for _, p := range o.Posts {
		if i, ok := idx[key(p)]; ok {
			d.Posts[i] = p
		} else {
			idx[key(p)] = len(d.Posts)
			d.Posts = append(d.Posts, p)
		}
	}
	akey := func(a AdRow) string {
		if a.ID != "" {
			return "id:" + a.ID
		}
		return "n:" + a.Campaign + "|" + a.AdSet + "|" + a.Name
	}
	aidx := map[string]int{}
	for i, a := range d.Ads {
		aidx[akey(a)] = i
	}
	for _, a := range o.Ads {
		if i, ok := aidx[akey(a)]; ok {
			d.Ads[i] = a
		} else {
			aidx[akey(a)] = len(d.Ads)
			d.Ads = append(d.Ads, a)
		}
	}
	if o.Currency != "" {
		d.Currency = o.Currency
	}
	if o.AdAcct != "" {
		d.AdAcct = o.AdAcct
	}
	for _, s := range o.Sources {
		if !contains(d.Sources, s) {
			d.Sources = append(d.Sources, s)
		}
	}
	d.Notes = append(d.Notes, o.Notes...)
	if o.Pulled.After(d.Pulled) {
		d.Pulled = o.Pulled
	}
	sort.SliceStable(d.Posts, func(i, j int) bool { return d.Posts[i].Time.After(d.Posts[j].Time) })
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}
