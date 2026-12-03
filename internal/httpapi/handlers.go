package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
)

// ---- auth ----

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if !s.loginLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Too many attempts. Wait a minute and try again.")
		return
	}
	var in struct{ Email, Password string }
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.Passwords.Current(r.Context())
	if err != nil {
		s.Log.Error("password store", "err", err)
		writeErr(w, http.StatusServiceUnavailable, "Sign-in is unavailable for a moment. Try again shortly.")
		return
	}
	emailOK := strings.EqualFold(strings.TrimSpace(in.Email), s.AdminEmail)
	pwOK := auth.CheckPassword(in.Password, cur.Hash) // always run, so timing doesn't reveal the email
	if !emailOK || !pwOK {
		writeErr(w, http.StatusUnauthorized, "That email and password don't match.")
		return
	}
	s.Sessions.Issue(w, s.AdminEmail, cur.FP)
	writeJSON(w, http.StatusOK, map[string]string{"user": s.AdminEmail})
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	s.Sessions.Clear(w)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) me(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"user": s.user(r), "ai": s.AI.Enabled()})
}

func (s *server) meta(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"stages": leads.Stages, "probability": leads.StageProbability, "sources": leads.Sources,
		"services": leads.Services, "interests": leads.Interests, "industries": leads.Industries,
		"sizes": leads.TeamSizes, "timelines": leads.Timelines, "decisions": leads.Decisions,
		"temps": leads.Temps, "lostReasons": leads.LostReasons, "actTypes": leads.ActTypes[:6],
		"ai": s.AI.Enabled(), "aiModel": s.aiModel(), "canva": s.Canva.Configured(),
	})
}

// ---- leads ----

func (s *server) storeErr(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, leads.ErrInvalid):
		writeErr(w, http.StatusBadRequest, err.Error())
	case errors.Is(err, leads.ErrNotFound):
		writeErr(w, http.StatusNotFound, "That lead no longer exists.")
	case errors.Is(err, leads.ErrNotReady):
		writeErr(w, http.StatusServiceUnavailable, "Still loading leads from Notion — try again in a few seconds.")
	case errors.Is(err, context.DeadlineExceeded):
		writeErr(w, http.StatusGatewayTimeout, "Notion took too long to answer. Try again.")
	default:
		s.Log.Error("store", "err", err)
		writeErr(w, http.StatusBadGateway, "Notion couldn't save that right now. Try again.")
	}
}

func (s *server) listLeads(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.List()
	if err != nil {
		s.storeErr(w, err)
		return
	}
	_, synced, _ := s.Store.Status()
	writeJSON(w, http.StatusOK, map[string]any{"leads": list, "syncedAt": synced})
}

func (s *server) createLead(w http.ResponseWriter, r *http.Request) {
	var l leads.Lead
	if err := readJSON(w, r, &l, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if r.URL.Query().Get("force") != "1" {
		if dup, ok := s.Store.FindDuplicate(l.Email, l.Phone); ok {
			writeJSON(w, http.StatusConflict, map[string]any{"error": "A lead with this email or phone already exists.", "duplicate": dup})
			return
		}
	}
	saved, err := s.Store.Create(r.Context(), l, "Added in Studio")
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

func (s *server) updateLead(w http.ResponseWriter, r *http.Request) {
	var l leads.Lead
	if err := readJSON(w, r, &l, 64<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	saved, err := s.Store.Update(r.Context(), r.PathValue("id"), l)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *server) moveLead(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Stage      string `json:"stage"`
		LostReason string `json:"lostReason"`
	}
	if err := readJSON(w, r, &in, 4<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	cur, err := s.Store.Get(r.PathValue("id"))
	if err != nil {
		s.storeErr(w, err)
		return
	}
	cur.Stage = in.Stage
	if in.Stage == "Lost" {
		cur.LostReason = in.LostReason
	}
	saved, err := s.Store.Update(r.Context(), cur.ID, cur)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, saved)
}

func (s *server) deleteLead(w http.ResponseWriter, r *http.Request) {
	if err := s.Store.Archive(r.Context(), r.PathValue("id")); err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) listActivities(w http.ResponseWriter, r *http.Request) {
	list, err := s.Store.Activities(r.Context(), r.PathValue("id"))
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"activities": list})
}

func (s *server) addActivity(w http.ResponseWriter, r *http.Request) {
	var a leads.Activity
	if err := readJSON(w, r, &a, 16<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	a.LeadID, a.At = r.PathValue("id"), time.Now()
	saved, err := s.Store.AddActivity(r.Context(), a)
	if err != nil {
		s.storeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, saved)
}

// importLeads adds up to 200 leads at once (from a CSV parsed in the browser),
// skipping rows whose email or phone is already in the pipeline.
func (s *server) importLeads(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Source string       `json:"source"`
		Rows   []leads.Lead `json:"rows"`
	}
	if err := readJSON(w, r, &in, 2<<20); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if len(in.Rows) > 200 {
		writeErr(w, http.StatusBadRequest, "Import up to 200 rows at a time.")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 3*time.Minute)
	defer cancel()
	added, skipped, failed := 0, 0, 0
	for _, l := range in.Rows {
		if l.Name == "" {
			l.Name = firstNonEmpty(l.Email, l.Phone)
		}
		if l.Name == "" {
			skipped++
			continue
		}
		if _, dup := s.Store.FindDuplicate(l.Email, l.Phone); dup {
			skipped++
			continue
		}
		if l.Source == "" {
			l.Source = in.Source
		}
		l.Stage = "New"
		if _, err := s.Store.Create(ctx, l, ""); err != nil {
			if errors.Is(err, leads.ErrInvalid) {
				skipped++
				continue
			}
			failed++
			if ctx.Err() != nil {
				break
			}
		} else {
			added++
		}
	}
	writeJSON(w, http.StatusOK, map[string]int{"added": added, "skipped": skipped, "failed": failed})
}

// ---- public website form ----

// publicLead accepts the website's "free audit" form. It is open to the
// internet, so it checks origin, rate-limits by IP, uses a honeypot field and
// a minimum fill time to stop bots, and only ever creates New leads.
func (s *server) publicLead(w http.ResponseWriter, r *http.Request) {
	if o := r.Header.Get("Origin"); o != "" && !s.originOK(o, r) {
		writeErr(w, http.StatusForbidden, "Not allowed.")
		return
	}
	s.Store.EnsureFresh(r.Context(), s.SyncEvery)
	if !s.formLimit.Allow(s.clientIP(r)) {
		writeErr(w, http.StatusTooManyRequests, "Thanks — we already have your request. If it's urgent, DM @aftermorphe on Instagram.")
		return
	}
	in := map[string]string{}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
			writeErr(w, http.StatusBadRequest, "Please check the form and try again.")
			return
		}
	} else if err := r.ParseForm(); err == nil {
		for k := range r.PostForm {
			in[k] = r.PostForm.Get(k)
		}
	}
	// Bots fill hidden fields and submit instantly; pretend success so they move on.
	if in["website_url"] != "" {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if ms, _ := strconv.Atoi(in["elapsed_ms"]); ms > 0 && ms < 2500 {
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	l := leads.Lead{
		Name: in["name"], Email: in["email"], Phone: in["phone"], Company: in["company"],
		Website: in["site"], City: in["city"], Source: "Website form", Stage: "New",
		Timeline: map[string]string{"ASAP": "ASAP", "This month": "This month", "1–3 months": "1–3 months", "Just exploring": "Just exploring"}[in["start"]],
		Consent:  in["consent"] == "true" || in["consent"] == "on",
		Campaign: in["utm_campaign"],
	}
	var notes []string
	for _, k := range []struct{ key, label string }{{"need", "Needs"}, {"budget", "Budget range"}, {"heard", "Heard via"}, {"message", "Message"}, {"utm_source", "UTM source"}, {"utm_medium", "UTM medium"}} {
		if v := strings.TrimSpace(in[k.key]); v != "" {
			notes = append(notes, k.label+": "+v)
		}
	}
	l.Notes = strings.Join(notes, "\n")
	if strings.Contains(in["budget"], "$") && !strings.Contains(in["budget"], "₹") {
		l.Currency = "USD"
	}
	if l.Email == "" && l.Phone == "" {
		writeErr(w, http.StatusBadRequest, "Add an email or a phone number so we can reach you.")
		return
	}
	if dup, ok := s.Store.FindDuplicate(l.Email, l.Phone); ok {
		// Returning visitor: log it on their existing lead instead of duplicating.
		_, _ = s.Store.AddActivity(r.Context(), leads.Activity{LeadID: dup.ID, Type: "Note", Text: "Submitted the website form again.\n" + l.Notes})
		writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
		return
	}
	if _, err := s.Store.Create(r.Context(), l, "Website form"); err != nil {
		if errors.Is(err, leads.ErrInvalid) {
			writeErr(w, http.StatusBadRequest, strings.ToUpper(err.Error()[:1])+err.Error()[1:]+".")
			return
		}
		s.Log.Error("public lead", "err", err)
		writeErr(w, http.StatusBadGateway, "We couldn't save that just now. Please DM @aftermorphe on Instagram.")
		return
	}
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (s *server) originOK(origin string, r *http.Request) bool {
	u, err := url.Parse(origin)
	if err != nil {
		return false
	}
	if s.AllowedOrigin != "" && strings.EqualFold(strings.TrimRight(origin, "/"), s.AllowedOrigin) {
		return true
	}
	return strings.EqualFold(u.Host, r.Host)
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func (s *server) aiModel() string {
	if s.AI == nil {
		return ""
	}
	return s.AI.Model
}
