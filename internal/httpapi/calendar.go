package httpapi

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/meetings"
	"github.com/aftermorphe/aftermorphe-studio/internal/tz"
)

// Calls with clients: one calendar (the agency's Google Calendar) is the
// source of truth. Booking checks it first, under a lock, so two calls can't
// take the same slot even when booked at the same moment from Studio and
// from Claude. Invitations go out as Studio's own designed email with the
// calendar invite attached (or Google's standard invite, if chosen).

const agencyTZ = "Asia/Kolkata"

func agencyLoc() *time.Location {
	if l, err := time.LoadLocation(agencyTZ); err == nil {
		return l
	}
	return ist
}

// ConflictError means the slot is already taken.
type ConflictError struct{ With []google.Event }

func (e *ConflictError) Error() string {
	names := make([]string, 0, len(e.With))
	for _, ev := range e.With {
		t := ""
		if s, err := time.Parse(time.RFC3339, ev.Start); err == nil {
			t = " at " + strings.ToLower(s.In(agencyLoc()).Format("3:04 PM"))
		}
		names = append(names, "“"+ev.Title+"”"+t)
	}
	return "That time is already booked: " + strings.Join(names, ", ") + ". Pick a free slot."
}

type bookIn struct {
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Date        string   `json:"date"`
	Time        string   `json:"time"`
	TimeZone    string   `json:"timeZone"`
	Minutes     int      `json:"minutes"`
	Attendees   []string `json:"attendees"`
	Meet        *bool    `json:"meet"`
	GuestName   string   `json:"guestName"`
	GuestTZ     string   `json:"guestTZ"`
	Lead        string   `json:"lead"`
	Client      string   `json:"client"`
	Style       string   `json:"style"` // "branded" (default) or "google"
}

func parseSlot(date, hm, tz string) (time.Time, string, error) {
	loc, err := time.LoadLocation(tz)
	if err != nil || tz == "" || tz == "Asia/Calcutta" {
		loc, tz = agencyLoc(), agencyTZ
	}
	t, err := time.ParseInLocation("2006-01-02 15:04", date+" "+hm, loc)
	if err != nil {
		return time.Time{}, tz, errors.New("Pick a date and a time.")
	}
	return t, tz, nil
}

func clampMinutes(m int) int {
	if m <= 0 || m > 480 {
		return 30
	}
	return m
}

// details fills in the agency's side of an email.
func (s *server) mailDetails(ctx context.Context, kind string) meetings.Details {
	b := s.bizRec()
	d := meetings.Details{Kind: kind, Business: str(b["name"]), Host: str(b["signatory"]), Phone: str(b["phone"]), Website: strings.TrimSuffix(s.PublicURL, "/"), TZ: agencyTZ}
	if d.Business == "" {
		d.Business = "Aftermorphe"
	}
	if s.Google != nil {
		if t, err := s.Google.Status(ctx); err == nil {
			d.HostEmail = t.Email
		}
	}
	if d.HostEmail == "" {
		d.HostEmail = str(b["email"])
	}
	return d
}

func fromName(d meetings.Details) string {
	if d.Host != "" && d.Host != d.Business {
		return d.Host + " · " + d.Business
	}
	return d.Business
}

func (s *server) sendMeetingMail(ctx context.Context, d meetings.Details) error {
	var to []string
	for _, g := range d.Guests {
		to = append(to, g.Email)
	}
	if len(to) == 0 {
		return nil
	}
	ics, method := d.ICS(time.Now())
	_, err := s.Google.SendEmail(ctx, google.Email{To: to, Subject: d.Subject(), Body: d.Text(), HTML: d.HTML(), FromName: fromName(d), Calendar: ics, CalMethod: method})
	return err
}

func guestsOf(emails []string, name string) []google.Guest {
	var out []google.Guest
	for _, e := range emails {
		if e = strings.TrimSpace(e); e != "" {
			out = append(out, google.Guest{Email: e})
		}
	}
	if len(out) == 1 && strings.TrimSpace(name) != "" {
		out[0].Name = strings.TrimSpace(name)
	}
	return out
}

// book creates a call after checking the slot is free.
func (s *server) book(ctx context.Context, in bookIn) (google.Event, error) {
	start, tz, err := parseSlot(in.Date, in.Time, in.TimeZone)
	if err != nil {
		return google.Event{}, err
	}
	if start.Before(time.Now().Add(-5 * time.Minute)) {
		return google.Event{}, errors.New("That time has already passed. Pick a later slot.")
	}
	mins := clampMinutes(in.Minutes)
	end := start.Add(time.Duration(mins) * time.Minute)
	if in.GuestTZ == "" {
		in.GuestTZ = s.guestZone(in.Lead, in.Client, in.Attendees)
	}
	guests := guestsOf(in.Attendees, in.GuestName)
	branded := in.Style != "google" && len(guests) > 0
	style := "google"
	if branded {
		style = "branded"
	}

	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	evs, err := s.Google.Events(ctx, start, end)
	if err != nil {
		return google.Event{}, err
	}
	if c := meetings.Conflicts(evs, start, end, ""); len(c) > 0 {
		return google.Event{}, &ConflictError{With: c}
	}
	priv := map[string]string{"am": "1", "amStyle": style}
	for k, v := range map[string]string{"amGuest": in.GuestName, "amGuestTZ": in.GuestTZ, "amLead": in.Lead, "amClient": in.Client} {
		if v = strings.TrimSpace(v); v != "" {
			priv[k] = v
		}
	}
	names := map[string]string{}
	for _, g := range guests {
		if g.Name != "" {
			names[strings.ToLower(g.Email)] = g.Name
		}
	}
	ev, err := s.Google.CreateMeeting(ctx, google.Meeting{Title: in.Title, Description: in.Description, Start: start, Minutes: mins, TimeZone: tz,
		Attendees: in.Attendees, Meet: in.Meet == nil || *in.Meet, Quiet: branded, Names: names, Private: priv})
	if err != nil {
		return google.Event{}, err
	}
	if branded {
		d := s.mailDetails(ctx, meetings.Invite)
		d.Title, d.Agenda, d.GuestName, d.Guests, d.Start, d.Minutes, d.GuestTZ, d.MeetLink, d.UID, d.Sequence =
			strings.TrimSpace(in.Title), in.Description, in.GuestName, guests, start, mins, in.GuestTZ, ev.MeetLink, ev.ICalUID, ev.Sequence
		if d.UID == "" {
			d.UID = ev.ID + "@google.com"
		}
		if err := s.sendMeetingMail(ctx, d); err != nil {
			// Nothing half-done: without the invitation the guest wouldn't know.
			_ = s.Google.CancelEvent(context.WithoutCancel(ctx), ev.ID, true)
			return google.Event{}, fmt.Errorf("couldn't send the invitation, so the call wasn't booked: %w", err)
		}
	}
	s.logOnLead(ctx, in.Lead, "Meeting", fmt.Sprintf("Booked %s on %s at %s%s", in.Title, start.Format("2 Jan 2006"), in.Time, ifs(ev.MeetLink != "", " · "+ev.MeetLink)))
	return ev, nil
}

// guestZone works out the guest's time zone from their client record (its
// time zone, else its country) or lead (country), matched by id, name or email.
func (s *server) guestZone(leadID, client string, emails []string) string {
	if s.Coll != nil {
		list, _ := s.Coll.List("clients")
		for _, c := range list {
			match := client != "" && strings.EqualFold(str(c["name"]), client)
			for _, e := range emails {
				if e != "" && strings.EqualFold(str(c["email"]), strings.TrimSpace(e)) {
					match = true
				}
			}
			if match {
				if z := tz.For(str(c["tz"]), str(c["country"])); z != "" {
					return z
				}
			}
		}
	}
	if leadID != "" && s.Store != nil {
		if l, err := s.Store.Get(leadID); err == nil {
			return tz.ForCountry(l.Country)
		}
	}
	return ""
}

// GET /api/calendar/zones: zones Studio offers and the country lookup.
func (s *server) calendarZones(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"zones": tz.Zones, "countries": tz.Countries, "agency": agencyTZ})
}

func ifs(ok bool, s string) string {
	if ok {
		return s
	}
	return ""
}

func (s *server) writeBookErr(w http.ResponseWriter, err error) {
	var c *ConflictError
	if errors.As(err, &c) {
		list := make([]map[string]string, 0, len(c.With))
		for _, e := range c.With {
			list = append(list, map[string]string{"id": e.ID, "title": e.Title, "start": e.Start, "end": e.End})
		}
		writeJSON(w, http.StatusConflict, map[string]any{"error": c.Error(), "conflicts": list})
		return
	}
	s.googleErr(w, err)
}

func (s *server) googleMeet(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in bookIn
	if err := readJSON(w, r, &in, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ev, err := s.book(r.Context(), in)
	if err != nil {
		s.writeBookErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, ev)
}

// GET /api/calendar?from=2026-12-07&to=2026-12-14
func (s *server) calendarEvents(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	loc := agencyLoc()
	from, err1 := time.ParseInLocation("2006-01-02", r.URL.Query().Get("from"), loc)
	to, err2 := time.ParseInLocation("2006-01-02", r.URL.Query().Get("to"), loc)
	if err1 != nil || err2 != nil || !to.After(from) || to.Sub(from) > 63*24*time.Hour {
		writeErr(w, http.StatusBadRequest, "Give from and to dates up to 9 weeks apart.")
		return
	}
	evs, err := s.Google.Events(r.Context(), from, to)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"events": evs, "tz": agencyTZ})
}

// GET /api/calendar/slots?date=2026-12-10&minutes=30[&ignore=eventId]
func (s *server) calendarSlots(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	q := r.URL.Query()
	loc := agencyLoc()
	day, err := time.ParseInLocation("2006-01-02", q.Get("date"), loc)
	if err != nil {
		writeErr(w, http.StatusBadRequest, "Pick a date.")
		return
	}
	mins := 30
	_, _ = fmt.Sscan(q.Get("minutes"), &mins)
	mins = clampMinutes(mins)
	evs, err := s.Google.Events(r.Context(), day, day.AddDate(0, 0, 1))
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"slots": meetings.Slots(evs, day, mins, loc, time.Now(), q.Get("ignore")), "tz": agencyTZ, "open": meetings.OpenHour, "close": meetings.CloseHour})
}

// POST /api/calendar/preview: the email exactly as it will be sent.
func (s *server) calendarPreview(w http.ResponseWriter, r *http.Request) {
	var in struct {
		bookIn
		Kind    string `json:"kind"`
		Message string `json:"message"`
		OldDate string `json:"oldDate"`
		OldTime string `json:"oldTime"`
	}
	if err := readJSON(w, r, &in, 32<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	if in.Kind != meetings.Update && in.Kind != meetings.Cancel {
		in.Kind = meetings.Invite
	}
	start, _, err := parseSlot(in.Date, in.Time, agencyTZ)
	if err != nil {
		start = time.Now().In(agencyLoc()).Truncate(time.Hour).Add(24 * time.Hour)
	}
	d := s.mailDetails(r.Context(), in.Kind)
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "Call with " + d.Business
	}
	d.Title, d.Agenda, d.Message, d.GuestName, d.Start, d.Minutes, d.GuestTZ = title, in.Description, in.Message, in.GuestName, start, clampMinutes(in.Minutes), in.GuestTZ
	d.Guests = guestsOf(in.Attendees, in.GuestName)
	if in.Meet == nil || *in.Meet {
		d.MeetLink = "https://meet.google.com/abc-defg-hij"
	}
	if t, _, err := parseSlot(in.OldDate, in.OldTime, agencyTZ); err == nil {
		d.OldStart = t
	}
	to := make([]string, 0, len(d.Guests))
	for _, g := range d.Guests {
		to = append(to, g.Email)
	}
	writeJSON(w, http.StatusOK, map[string]any{"subject": d.Subject(), "html": d.HTML(), "from": fromName(d), "fromEmail": d.HostEmail, "to": to})
}

// eventMail is the email for an existing event Studio booked.
func (s *server) eventMail(ctx context.Context, kind string, ev google.Event, start time.Time, mins int, message string) meetings.Details {
	d := s.mailDetails(ctx, kind)
	d.Title, d.Agenda, d.Message, d.Guests, d.Start, d.Minutes, d.MeetLink, d.UID, d.Sequence =
		ev.Title, ev.Description, message, ev.Guests, start, mins, ev.MeetLink, ev.ICalUID, ev.Sequence
	d.GuestName, d.GuestTZ = ev.Private["amGuest"], ev.Private["amGuestTZ"]
	if d.UID == "" {
		d.UID = ev.ID + "@google.com"
	}
	return d
}

func evSpan(ev google.Event) (time.Time, int) {
	s, err1 := time.Parse(time.RFC3339, ev.Start)
	e, err2 := time.Parse(time.RFC3339, ev.End)
	if err1 != nil || err2 != nil {
		return s, 30
	}
	return s, int(e.Sub(s).Minutes())
}

func (s *server) cancelMeeting(ctx context.Context, id, message string) (google.Event, string, error) {
	ev, err := s.Google.GetEvent(ctx, id)
	if err != nil {
		return ev, "", err
	}
	if !ev.Organizer {
		return ev, "", errors.New("Someone else organised this event, so only they can cancel it. You can decline it in Google Calendar.")
	}
	branded := ev.Private["amStyle"] == "branded" && len(ev.Guests) > 0
	if err := s.Google.CancelEvent(ctx, id, branded); err != nil {
		return ev, "", err
	}
	warn := ""
	if branded {
		start, mins := evSpan(ev)
		d := s.eventMail(ctx, meetings.Cancel, ev, start, mins, message)
		d.Sequence = ev.Sequence + 1
		if err := s.sendMeetingMail(ctx, d); err != nil {
			warn = "The call is cancelled, but the email to the guest didn't go: " + err.Error()
		}
	}
	s.logOnLead(ctx, ev.Private["amLead"], "Meeting", "Cancelled "+ev.Title+ifs(strings.TrimSpace(message) != "", ": "+strings.TrimSpace(message)))
	return ev, warn, nil
}

// POST /api/calendar/{id}/cancel {message}
func (s *server) calendarCancel(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Message string `json:"message"`
	}
	_ = readJSON(w, r, &in, 8<<10)
	_, warn, err := s.cancelMeeting(r.Context(), r.PathValue("id"), in.Message)
	if err != nil {
		s.googleErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "warning": warn})
}

func (s *server) moveMeeting(ctx context.Context, id, date, hm string, mins int, message string) (google.Event, string, error) {
	start, tz, err := parseSlot(date, hm, agencyTZ)
	if err != nil {
		return google.Event{}, "", err
	}
	if start.Before(time.Now()) {
		return google.Event{}, "", errors.New("That time has already passed. Pick a later slot.")
	}
	ev, err := s.Google.GetEvent(ctx, id)
	if err != nil {
		return ev, "", err
	}
	if !ev.Organizer {
		return ev, "", errors.New("Someone else organised this event, so only they can move it.")
	}
	oldStart, oldMins := evSpan(ev)
	if mins <= 0 {
		mins = oldMins
	}
	mins = clampMinutes(mins)
	end := start.Add(time.Duration(mins) * time.Minute)
	branded := ev.Private["amStyle"] == "branded" && len(ev.Guests) > 0

	s.bookMu.Lock()
	defer s.bookMu.Unlock()
	evs, err := s.Google.Events(ctx, start, end)
	if err != nil {
		return ev, "", err
	}
	if c := meetings.Conflicts(evs, start, end, id); len(c) > 0 {
		return ev, "", &ConflictError{With: c}
	}
	moved, err := s.Google.MoveEvent(ctx, id, start, mins, tz, branded)
	if err != nil {
		return ev, "", err
	}
	warn := ""
	if branded {
		d := s.eventMail(ctx, meetings.Update, moved, start, mins, message)
		if moved.Private == nil {
			d.GuestName, d.GuestTZ = ev.Private["amGuest"], ev.Private["amGuestTZ"]
		}
		d.OldStart = oldStart
		if d.Sequence <= ev.Sequence {
			d.Sequence = ev.Sequence + 1
		}
		if err := s.sendMeetingMail(ctx, d); err != nil {
			warn = "The call has moved, but the email to the guest didn't go: " + err.Error()
		}
	}
	s.logOnLead(ctx, ev.Private["amLead"], "Meeting", fmt.Sprintf("Moved %s to %s at %s", ev.Title, start.Format("2 Jan 2006"), hm))
	return moved, warn, nil
}

// POST /api/calendar/{id}/move {date, time, minutes, message}
func (s *server) calendarMove(w http.ResponseWriter, r *http.Request) {
	if !s.needGoogle(w) {
		return
	}
	var in struct {
		Date, Time, Message string
		Minutes             int
	}
	if err := readJSON(w, r, &in, 8<<10); err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	ev, warn, err := s.moveMeeting(r.Context(), r.PathValue("id"), in.Date, in.Time, in.Minutes, in.Message)
	if err != nil {
		s.writeBookErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"event": ev, "warning": warn})
}
