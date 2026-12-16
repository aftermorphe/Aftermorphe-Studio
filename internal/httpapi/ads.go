package httpapi

import (
	"context"
	"errors"
	"math"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
)

// The Ads page: manage Aftermorphe's own ad accounts (see, pause, resume,
// change daily budgets), research prospect brands from their public
// Instagram profile, and keep a board of ads worth learning from.

func (s *server) adAccountParam(r *http.Request) string {
	act := strings.TrimSpace(r.URL.Query().Get("act"))
	if act == "" {
		act = s.Keys.Get("meta", "adAccount")
	}
	if act == "" {
		return ""
	}
	n, err := strconv.ParseInt(strings.TrimPrefix(act, "act_"), 10, 64)
	if err != nil || n <= 0 {
		return ""
	}
	return "act_" + strconv.FormatInt(n, 10)
}

// adsManage returns the ad account's campaigns, ad sets and ads with their
// numbers for the period (?period=today|7|14|30|90).
func (s *server) adsManage(w http.ResponseWriter, r *http.Request) {
	if !s.Meta.Configured() {
		writeErr(w, http.StatusConflict, "Meta isn't connected: add the system user token in Connections → API keys → Meta.")
		return
	}
	act := s.adAccountParam(r)
	if act == "" {
		writeErr(w, http.StatusBadRequest, "Choose an ad account.")
		return
	}
	period := r.URL.Query().Get("period")
	if _, ok := meta.Presets[period]; !ok {
		period = "7"
	}
	key := "manage:" + act + ":" + period
	if v, ok := s.anCache.Load(key); ok && r.URL.Query().Get("fresh") != "1" {
		if e := v.(anEntry); time.Since(e.at) < 2*time.Minute {
			writeJSON(w, http.StatusOK, e.val["tree"])
			return
		}
	}
	ctx, cancel := context.WithTimeout(r.Context(), 60*time.Second)
	defer cancel()
	t, err := s.Meta.Manage(ctx, act, period)
	if err != nil {
		writeErr(w, http.StatusBadGateway, "Meta: "+err.Error())
		return
	}
	s.anCache.Store(key, anEntry{at: time.Now(), val: map[string]any{"tree": t}})
	writeJSON(w, http.StatusOK, t)
}

func (s *server) forgetManage(act string) {
	s.anCache.Range(func(k, _ any) bool {
		if ks, ok := k.(string); ok && strings.HasPrefix(ks, "manage:"+act+":") {
			s.anCache.Delete(k)
		}
		return true
	})
}

// adsChange pauses or resumes an item, or sets its daily budget. Only from
// the Studio page (signed-in admin); never from the Claude connector.
func (s *server) adsChange(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Act    string  `json:"act"`
		ID     string  `json:"id"`
		Status string  `json:"status"` // ACTIVE or PAUSED
		Daily  float64 `json:"daily"`  // new daily budget, in the account currency
	}
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if !s.Meta.Configured() {
		writeErr(w, http.StatusConflict, "Meta isn't connected.")
		return
	}
	r.URL.RawQuery = url.Values{"act": {strings.TrimSpace(in.Act)}}.Encode()
	act := s.adAccountParam(r)
	if act == "" {
		writeErr(w, http.StatusBadRequest, "Choose an ad account.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	var err error
	what := ""
	switch {
	case in.Status != "" && in.Daily == 0:
		err = s.Meta.SetStatus(ctx, act, in.ID, in.Status)
		what = "status " + in.Status
	case in.Daily > 0 && in.Status == "":
		if math.IsInf(in.Daily, 0) || math.IsNaN(in.Daily) || in.Daily > 1e9 {
			writeErr(w, http.StatusBadRequest, "That budget isn't a valid amount.")
			return
		}
		cur, cerr := s.Meta.Currency(ctx, act)
		if cerr != nil {
			writeErr(w, http.StatusBadGateway, "Meta: "+cerr.Error())
			return
		}
		err = s.Meta.SetDailyBudget(ctx, act, in.ID, cur, in.Daily)
		what = "daily budget"
	default:
		writeErr(w, http.StatusBadRequest, "Send either a status or a daily budget.")
		return
	}
	if err != nil {
		if errors.Is(err, meta.ErrNotInAccount) {
			writeErr(w, http.StatusForbidden, err.Error())
			return
		}
		msg := err.Error()
		if strings.Contains(msg, "(#200)") || strings.Contains(strings.ToLower(msg), "permission") {
			msg = "Meta refused: Studio's token needs the ads_management permission and the ad account assigned with Manage access. " + msg
		}
		writeErr(w, http.StatusBadGateway, msg)
		return
	}
	s.Log.Info("ad changed", "by", logStr(s.user(r)), "act", logStr(act), "id", logStr(in.ID), "what", logStr(what))
	s.forgetManage(act)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// adsProspect looks up a brand's public Instagram profile (it must be a
// business or creator account) and works out how active it is.
func (s *server) adsProspect(w http.ResponseWriter, r *http.Request) {
	u := strings.TrimPrefix(strings.TrimSpace(r.URL.Query().Get("u")), "@")
	if i := strings.Index(u, "instagram.com/"); i >= 0 {
		u = strings.Split(strings.Trim(u[i+len("instagram.com/"):], "/"), "/")[0]
	}
	u = strings.ToLower(strings.SplitN(u, "?", 2)[0])
	if u == "" || len(u) > 30 || strings.Trim(u, "abcdefghijklmnopqrstuvwxyz0123456789._") != "" {
		writeErr(w, http.StatusBadRequest, "Type an Instagram username, like @brandname.")
		return
	}
	own := s.Keys.Get("meta", "account")
	if !s.Meta.Configured() || own == "" {
		writeErr(w, http.StatusConflict, "Connect Meta and Studio's Instagram account first (Connections → API keys → Meta).")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 30*time.Second)
	defer cancel()
	d, err := s.Meta.Discover(ctx, own, u)
	if err != nil {
		writeErr(w, http.StatusBadGateway, err.Error())
		return
	}
	a := d.Account
	posts := d.Posts
	sort.Slice(posts, func(i, j int) bool { return posts[i].Time.After(posts[j].Time) })
	var inter float64
	n := min(len(posts), 12)
	for _, p := range posts[:n] {
		inter += max(p.Likes, 0) + max(p.Comments, 0)
	}
	eng := 0.0
	if n > 0 && a.Followers > 0 {
		eng = math.Round(inter/float64(n)/a.Followers*10000) / 100
	}
	month := 0
	for _, p := range posts {
		if time.Since(p.Time) <= 30*24*time.Hour {
			month++
		}
	}
	last := ""
	if len(posts) > 0 {
		last = posts[0].Time.In(ist).Format("2006-01-02")
	}
	var recent []map[string]any
	for _, p := range posts[:min(len(posts), 6)] {
		recent = append(recent, map[string]any{"thumb": p.Thumb, "link": p.Permalink, "likes": p.Likes, "comments": p.Comments, "type": p.Type, "date": p.Time.In(ist).Format("2006-01-02")})
	}
	name := a.Name
	if name == "" {
		name = a.Username
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"handle": a.Username, "name": name, "bio": a.Bio, "website": a.Website, "picture": a.Picture,
		"followers": a.Followers, "posts": a.Media, "engagement": eng, "perWeek": math.Round(float64(month)/30*7*10) / 10,
		"lastPost": last, "recent": recent, "adLibrary": adLibraryURL(name),
	})
}

// adLibraryURL opens Meta's public Ad Library on a brand's live ads in India.
// The Ad Library API doesn't return ordinary ads shown only outside the EU,
// so Studio links to the public page instead.
func adLibraryURL(q string) string {
	v := url.Values{"active_status": {"active"}, "ad_type": {"all"}, "country": {"IN"}, "media_type": {"all"},
		"search_type": {"keyword_unordered"}, "q": {q}}
	return "https://www.facebook.com/ads/library/?" + v.Encode()
}

// swipeImage reports whether a Drive file is the picture of a saved ad, so
// the image thumbnail route may show it.
func (s *server) swipeImage(id string) bool {
	recs, err := s.Coll.List("swipes")
	if err != nil {
		return false
	}
	for _, r := range recs {
		if str(r["img"]) == id {
			return true
		}
	}
	return false
}
