package audit

import (
	"bytes"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// CSV limits for uploads.
const (
	MaxCSVBytes = 8 << 20
	MaxCSVRows  = 20000
)

// ParseCSV reads an export from Meta Business Suite (Instagram content) or
// Ads Manager and returns it as a Dataset. Column names are matched loosely,
// because Meta changes them between versions and languages of the export.
func ParseCSV(name string, data []byte) (Dataset, error) {
	if len(data) > MaxCSVBytes {
		return Dataset{}, fmt.Errorf("%s is larger than %d MB", name, MaxCSVBytes>>20)
	}
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))
	r := csv.NewReader(bytes.NewReader(data))
	r.FieldsPerRecord = -1
	r.LazyQuotes = true
	if bytes.Count(data[:min(len(data), 4096)], []byte(";")) > bytes.Count(data[:min(len(data), 4096)], []byte(",")) {
		r.Comma = ';'
	}
	head, err := r.Read()
	if err != nil {
		return Dataset{}, fmt.Errorf("%s: couldn't read the header row", name)
	}
	cols := newCols(head)
	var rows [][]string
	for {
		rec, err := r.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return Dataset{}, fmt.Errorf("%s: %v", name, err)
		}
		if len(rows) >= MaxCSVRows {
			return Dataset{}, fmt.Errorf("%s has more than %d rows", name, MaxCSVRows)
		}
		rows = append(rows, rec)
	}
	switch {
	case cols.has("amount spent", "spend", "importe gastado"):
		return parseAds(cols, rows), nil
	case cols.has("permalink", "post id", "publish time", "post type"):
		return parsePosts(cols, rows), nil
	}
	return Dataset{}, errors.New(name + " doesn't look like an Instagram content export or an Ads Manager export. Export posts from Meta Business Suite (Insights → Content → Export) or ads from Ads Manager (Reports → Export → CSV).")
}

type cols struct {
	names []string
}

func newCols(h []string) cols {
	c := cols{}
	for _, x := range h {
		c.names = append(c.names, strings.ToLower(strings.TrimSpace(x)))
	}
	return c
}

// find returns the index of the first column whose name contains any of the
// keys (keys are tried in order), skipping names that contain an excluded word.
func (c cols) find(keys []string, exclude ...string) int {
	for _, k := range keys {
		for i, n := range c.names {
			if !strings.Contains(n, k) {
				continue
			}
			skip := false
			for _, e := range exclude {
				if strings.Contains(n, e) {
					skip = true
				}
			}
			if !skip {
				return i
			}
		}
	}
	return -1
}

func (c cols) has(keys ...string) bool { return c.find(keys) >= 0 }

func cell(rec []string, i int) string {
	if i < 0 || i >= len(rec) {
		return ""
	}
	return strings.TrimSpace(rec[i])
}

var numClean = regexp.MustCompile(`[^0-9.\-]`)

// num reads a number like "1,234", "12.5%", "₹1,200.50"; missing is -1.
func num(s string) float64 {
	s = strings.TrimSpace(s)
	if s == "" || s == "-" || strings.EqualFold(s, "n/a") {
		return -1
	}
	v, err := strconv.ParseFloat(numClean.ReplaceAllString(s, ""), 64)
	if err != nil {
		return -1
	}
	return v
}

var timeLayouts = []string{
	"01/02/2006 15:04", "01/02/2006 15:04:05", "2006-01-02 15:04", "2006-01-02T15:04:05-0700", "2006-01-02T15:04:05Z07:00",
	"2006-01-02 15:04:05", "02/01/2006 15:04", "2006-01-02", "01/02/2006", "Jan 2, 2006 3:04 PM",
}

func parseTime(s string, loc *time.Location) time.Time {
	s = strings.TrimSpace(s)
	for _, l := range timeLayouts {
		if t, err := time.ParseInLocation(l, s, loc); err == nil {
			return t
		}
	}
	return time.Time{}
}

// IST is the time zone audits report in.
var IST = time.FixedZone("IST", 5*3600+1800)

func postType(s string) string {
	s = strings.ToLower(s)
	switch {
	case strings.Contains(s, "reel"):
		return "REEL"
	case strings.Contains(s, "carousel"), strings.Contains(s, "album"):
		return "CAROUSEL"
	case strings.Contains(s, "video"):
		return "VIDEO"
	case strings.Contains(s, "story"):
		return "STORY"
	}
	return "IMAGE"
}

func parsePosts(c cols, rows [][]string) Dataset {
	ix := map[string]int{
		"id": c.find([]string{"post id", "media id"}), "user": c.find([]string{"account username", "username"}),
		"name": c.find([]string{"account name"}), "cap": c.find([]string{"description", "caption"}),
		"dur": c.find([]string{"duration"}), "time": c.find([]string{"publish time", "published", "date"}),
		"link": c.find([]string{"permalink", "link"}), "type": c.find([]string{"post type", "media type", "type"}),
		"views": c.find([]string{"views", "plays", "impressions"}), "reach": c.find([]string{"reach"}),
		"likes": c.find([]string{"likes"}), "shares": c.find([]string{"shares"}), "follows": c.find([]string{"follows"}),
		"comments": c.find([]string{"comments"}, "data comment"), "saves": c.find([]string{"saves", "saved"}),
		"watch": c.find([]string{"average watch", "avg. watch", "average time"}), "skip": c.find([]string{"skip"}),
	}
	d := Dataset{Sources: []string{"Instagram export"}, Pulled: time.Now()}
	for _, r := range rows {
		p := Post{
			ID: cell(r, ix["id"]), Caption: cell(r, ix["cap"]), Permalink: cell(r, ix["link"]), Type: postType(cell(r, ix["type"])),
			Time: parseTime(cell(r, ix["time"]), IST), Views: num(cell(r, ix["views"])), Reach: num(cell(r, ix["reach"])),
			Likes: num(cell(r, ix["likes"])), Comments: num(cell(r, ix["comments"])), Saves: num(cell(r, ix["saves"])),
			Shares: num(cell(r, ix["shares"])), Follows: num(cell(r, ix["follows"])), AvgWatchSec: num(cell(r, ix["watch"])),
			SkipRate: num(cell(r, ix["skip"])), DurationSec: num(cell(r, ix["dur"])),
		}
		if p.ID == "" && p.Permalink == "" {
			continue
		}
		if p.Type == "STORY" {
			continue // stories are a different game; the audit is about the feed
		}
		if d.Account.Username == "" {
			d.Account.Username = strings.TrimPrefix(cell(r, ix["user"]), "@")
			d.Account.Name = cell(r, ix["name"])
		}
		d.Posts = append(d.Posts, p)
	}
	return d
}

var currencyIn = regexp.MustCompile(`\(([A-Z]{3})\)`)

func parseAds(c cols, rows [][]string) Dataset {
	spendCol := c.find([]string{"amount spent", "spend", "importe gastado"})
	ix := map[string]int{
		"id": c.find([]string{"ad id"}), "name": c.find([]string{"ad name"}), "camp": c.find([]string{"campaign name", "campaign"}),
		"set": c.find([]string{"ad set name", "ad set"}), "spend": spendCol, "impr": c.find([]string{"impressions"}),
		"reach": c.find([]string{"reach"}), "freq": c.find([]string{"frequency"}),
		"clicks": c.find([]string{"link clicks", "clicks (all)", "clicks"}, "cost", "cpc", "ctr", "rate"),
		"purch":  c.find([]string{"purchases"}, "value", "cost", "roas"), "rev": c.find([]string{"purchases conversion value", "conversion value", "purchase value"}),
		"res": c.find([]string{"results"}, "cost"), "rtype": c.find([]string{"result indicator", "result type"}),
		"start": c.find([]string{"reporting starts"}), "end": c.find([]string{"reporting ends"}),
	}
	d := Dataset{Sources: []string{"Ads export"}, Pulled: time.Now()}
	if m := currencyIn.FindStringSubmatch(strings.ToUpper(c.names[spendCol])); m != nil {
		d.Currency = m[1]
	}
	for _, r := range rows {
		name := cell(r, ix["name"])
		camp := cell(r, ix["camp"])
		if name == "" && camp == "" {
			continue
		}
		a := AdRow{
			ID: cell(r, ix["id"]), Name: name, Campaign: camp, AdSet: cell(r, ix["set"]), Spend: num(cell(r, ix["spend"])),
			Impr: num(cell(r, ix["impr"])), Reach: num(cell(r, ix["reach"])), Frequency: num(cell(r, ix["freq"])),
			Clicks: num(cell(r, ix["clicks"])), Purchases: num(cell(r, ix["purch"])), Revenue: num(cell(r, ix["rev"])),
			Results: num(cell(r, ix["res"])), ResultType: cell(r, ix["rtype"]),
		}
		if a.Name == "" {
			a.Name = a.Campaign
		}
		d.Ads = append(d.Ads, a)
		if t := parseTime(cell(r, ix["start"]), IST); !t.IsZero() && (d.From.IsZero() || t.Before(d.From)) {
			d.From = t
		}
		if t := parseTime(cell(r, ix["end"]), IST); t.After(d.To) {
			d.To = t
		}
	}
	return d
}
