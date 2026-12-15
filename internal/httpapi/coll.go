package httpapi

import (
	"context"
	"errors"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"net/http"
	"sort"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
)

func (s *server) collErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errPaymentsChanged):
		writeErr(w, http.StatusConflict, err.Error())
	case errors.Is(err, ledger.ErrInvalid), errors.Is(err, ledger.ErrReversed):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, coll.ErrUnknown):
		writeErr(w, http.StatusNotFound, "Unknown section.")
	case errors.Is(err, coll.ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, coll.ErrNotFound):
		writeErr(w, http.StatusNotFound, "That item no longer exists.")
	case errors.Is(err, coll.ErrNotReady):
		writeErr(w, http.StatusServiceUnavailable, "Still loading from Notion. Try again in a few seconds.")
	case errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusGatewayTimeout, "Notion took too long to answer. Try again.")
	default:
		s.Log.Error("collection", "err", err)
		writeErr(w, http.StatusBadGateway, "Notion couldn't do that right now. Try again.")
	}
}

func (s *server) collSpecs(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, coll.Specs)
}

// collAll returns every collection at once: one request fills the whole Studio.
func (s *server) collAll(w http.ResponseWriter, r *http.Request) {
	out := map[string]any{}
	errs := map[string]string{}
	for _, sp := range coll.Specs {
		if sp.Key == "webstats" { // read by Analytics only
			continue
		}
		if err := s.Coll.Fresh(r.Context(), sp.Key, s.SyncEvery); err != nil {
			errs[sp.Key] = err.Error()
		}
		list, err := s.Coll.List(sp.Key)
		if err != nil {
			errs[sp.Key] = err.Error()
			list = []coll.Rec{}
		}
		out[sp.Key] = list
	}
	if len(errs) > 0 {
		out["_errors"] = errs
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *server) collList(w http.ResponseWriter, r *http.Request) {
	key := r.PathValue("key")
	if err := s.Coll.Fresh(r.Context(), key, s.SyncEvery); err != nil {
		s.collErr(w, err)
		return
	}
	list, err := s.Coll.List(key)
	if err != nil {
		s.collErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, list)
}

func (s *server) collCreate(w http.ResponseWriter, r *http.Request) {
	var in coll.Rec
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var rec coll.Rec
	var err error
	switch r.PathValue("key") {
	case "inv":
		rec, err = s.saveInvoice(r.Context(), "", in, s.user(r), false)
	case "biz":
		s.keepLegacy("", in)
		rec, err = s.Coll.Create(r.Context(), "biz", in)
	default:
		rec, err = s.Coll.Create(r.Context(), r.PathValue("key"), in)
	}
	if err != nil {
		s.collErr(w, err)
		return
	}
	s.bumpSite(r.PathValue("key"))
	s.afterCreate(r.PathValue("key"), rec)
	writeJSON(w, http.StatusCreated, rec)
}

func (s *server) collUpdate(w http.ResponseWriter, r *http.Request) {
	var in coll.Rec
	if err := readJSON(w, r, &in, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	var rec coll.Rec
	var err error
	switch id := r.PathValue("id"); r.PathValue("key") {
	case "inv":
		rec, err = s.saveInvoice(r.Context(), id, in, s.user(r), false)
	case "biz":
		s.keepLegacy(id, in)
		rec, err = s.Coll.Update(r.Context(), "biz", id, in)
	default:
		rec, err = s.Coll.Update(r.Context(), r.PathValue("key"), id, in)
	}
	if err != nil {
		s.collErr(w, err)
		return
	}
	s.bumpSite(r.PathValue("key"))
	writeJSON(w, http.StatusOK, rec)
}

func (s *server) collDelete(w http.ResponseWriter, r *http.Request) {
	if r.PathValue("key") == "posts" {
		// A post Instagram is publishing right now can't be deleted: the
		// publish would finish with nowhere to record the live link.
		if recs, err := s.Coll.List("posts"); err == nil {
			for _, p := range recs {
				if p["_id"] == r.PathValue("id") && p["status"] == "Publishing" {
					writeErr(w, http.StatusConflict, "This post is being published right now. Wait a moment, then try again.")
					return
				}
			}
		}
	}
	if err := s.Coll.Delete(r.Context(), r.PathValue("key"), r.PathValue("id")); err != nil {
		s.collErr(w, err)
		return
	}
	s.bumpSite(r.PathValue("key"))
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

// bumpSite forgets the cached public site data after an edit to it.
func (s *server) bumpSite(key string) {
	if sp, ok := coll.SpecFor(key); ok && sp.Public {
		s.siteMu.Lock()
		s.siteAt = time.Time{}
		s.siteMu.Unlock()
	}
}

// publicSite is what the website needs: visible testimonials and projects,
// and prices. No contact details or internal fields leave the server.
func (s *server) publicSite(w http.ResponseWriter, r *http.Request) {
	s.siteMu.Lock()
	if s.siteBody != nil && time.Since(s.siteAt) < 30*time.Second {
		body := s.siteBody
		s.siteMu.Unlock()
		w.Header().Set("Cache-Control", "public, max-age=30")
		writeJSON(w, http.StatusOK, body)
		return
	}
	s.siteMu.Unlock()

	pick := func(rec coll.Rec, keys ...string) map[string]any {
		m := map[string]any{}
		for _, k := range keys {
			if v, ok := rec[k]; ok {
				m[k] = v
			}
		}
		return m
	}
	ordered := func(key string, keys ...string) []map[string]any {
		_ = s.Coll.Fresh(r.Context(), key, s.SyncEvery)
		list, _ := s.Coll.List(key)
		sort.SliceStable(list, func(i, j int) bool {
			a, _ := list[i]["order"].(float64)
			b, _ := list[j]["order"].(float64)
			return a < b
		})
		out := []map[string]any{}
		for _, rec := range list {
			if v, _ := rec["visible"].(bool); v {
				out = append(out, pick(rec, keys...))
			}
		}
		return out
	}
	body := map[string]any{
		"testimonials": ordered("testimonials", "name", "role", "company", "quote", "rating", "colour", "photo"),
		"work":         ordered("work", "title", "client", "category", "summary", "metric", "metricLabel", "link", "colour", "cover"),
	}
	_ = s.Coll.Fresh(r.Context(), "prices", s.SyncEvery)
	if prices, err := s.Coll.List("prices"); err == nil && len(prices) > 0 {
		pk, of := map[string]any{}, map[string]any{}
		for _, p := range prices {
			id, _ := p["id"].(string)
			if id == "" {
				continue
			}
			inr, _ := p["inr"].(float64)
			usd, _ := p["usd"].(float64)
			hidden, _ := p["hidden"].(bool)
			if p["kind"] == "Package" {
				pk[id] = map[string]any{"INR": inr, "USD": usd, "n": p["name"], "d": p["desc"], "hide": hidden}
				continue
			}
			unit, _ := p["unit"].(string)
			if unit == "once" {
				unit = ""
			}
			of[id] = map[string]any{"n": p["name"], "d": p["desc"], "c": p["category"], "p": inr, "pu": usd, "u": unit, "hide": hidden}
		}
		body["pricing"] = map[string]any{"pk": pk, "of": of}
	}
	s.siteMu.Lock()
	s.siteBody, s.siteAt = body, time.Now()
	s.siteMu.Unlock()
	w.Header().Set("Cache-Control", "public, max-age=30")
	writeJSON(w, http.StatusOK, body)
}
