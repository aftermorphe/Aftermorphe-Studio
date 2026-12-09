package httpapi

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

// fakeCal is a small Google Calendar + Gmail: events live in memory.
type fakeCal struct {
	*httptest.Server
	mu       sync.Mutex
	events   map[string]map[string]any
	n        int
	mails    []string
	updates  []string // sendUpdates of each write
	failMail bool
}

func newFakeCal(t *testing.T) *fakeCal {
	f := &fakeCal{events: map[string]map[string]any{}}
	f.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		b, _ := io.ReadAll(r.Body)
		const base = "/cal/calendars/primary/events"
		switch {
		case r.URL.Path == "/token":
			w.Write([]byte(`{"access_token":"at","expires_in":3600}`))
		case r.URL.Path == "/gmail/users/me/messages/send":
			if f.failMail {
				w.WriteHeader(500)
				w.Write([]byte(`{"error":{"message":"boom"}}`))
				return
			}
			var m struct{ Raw string }
			json.Unmarshal(b, &m)
			raw, _ := base64.RawURLEncoding.DecodeString(m.Raw)
			f.mails = append(f.mails, string(raw))
			w.Write([]byte(`{"id":"m1"}`))
		case r.URL.Path == base && r.Method == "GET":
			from, _ := time.Parse(time.RFC3339, r.URL.Query().Get("timeMin"))
			to, _ := time.Parse(time.RFC3339, r.URL.Query().Get("timeMax"))
			var items []any
			for _, e := range f.events {
				s, _ := time.Parse(time.RFC3339, e["start"].(map[string]any)["dateTime"].(string))
				en, _ := time.Parse(time.RFC3339, e["end"].(map[string]any)["dateTime"].(string))
				if s.Before(to) && en.After(from) {
					items = append(items, e)
				}
			}
			json.NewEncoder(w).Encode(map[string]any{"items": items})
		case r.URL.Path == base && r.Method == "POST":
			var e map[string]any
			json.Unmarshal(b, &e)
			f.n++
			id := "ev" + string(rune('0'+f.n))
			e["id"], e["iCalUID"], e["sequence"], e["organizer"] = id, id+"@google.com", float64(0), map[string]any{"self": true, "email": "a@b.co"}
			if e["conferenceData"] != nil {
				e["hangoutLink"] = "https://meet.google.com/" + id
			}
			f.events[id] = e
			f.updates = append(f.updates, r.URL.Query().Get("sendUpdates"))
			json.NewEncoder(w).Encode(e)
		case strings.HasPrefix(r.URL.Path, base+"/"):
			id := strings.TrimPrefix(r.URL.Path, base+"/")
			e, ok := f.events[id]
			if !ok {
				w.WriteHeader(404)
				w.Write([]byte(`{"error":{"message":"Not Found"}}`))
				return
			}
			switch r.Method {
			case "GET":
				json.NewEncoder(w).Encode(e)
			case "DELETE":
				delete(f.events, id)
				f.updates = append(f.updates, r.URL.Query().Get("sendUpdates"))
				w.WriteHeader(204)
			case "PATCH":
				var p map[string]any
				json.Unmarshal(b, &p)
				e["start"], e["end"] = p["start"], p["end"]
				e["sequence"] = e["sequence"].(float64) + 1
				f.updates = append(f.updates, r.URL.Query().Get("sendUpdates"))
				json.NewEncoder(w).Encode(e)
			}
		default:
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.Close)
	return f
}

func TestCalendarBookingNoDoubleBookCancelMove(t *testing.T) {
	f := newFakeCal(t)
	e := setupWith(t, func(d *Deps) {
		d.Google = &google.Client{ClientID: "id", ClientSecret: "sec", Store: &google.MemStore{}, TokenURL: f.URL + "/token", CalendarURL: f.URL + "/cal", GmailURL: f.URL + "/gmail"}
		d.Google.Store.Save(context.Background(), google.Token{Refresh: "r", Email: "a@b.co"})
	})
	e.login(t)
	day := time.Now().In(agencyLoc()).AddDate(0, 0, 2).Format("2006-01-02")
	book := map[string]any{"title": "Minted × Aftermorphe", "date": day, "time": "11:00", "minutes": 30, "attendees": []string{"riya@minted.in"}, "guestName": "Riya Sen", "description": "Goals\nBudget"}

	// The client's country gives their time zone.
	if resp, _ := e.do(t, "POST", "/api/c/clients", map[string]any{"name": "Minted", "email": "riya@minted.in", "country": "United Kingdom"}, true); resp.StatusCode >= 300 {
		t.Fatalf("client: %d", resp.StatusCode)
	}

	// Preview renders the same template that is sent.
	resp, out := e.do(t, "POST", "/api/calendar/preview", book, true)
	if resp.StatusCode != 200 || !strings.Contains(out["html"].(string), "Hi Riya,") || !strings.HasPrefix(out["subject"].(string), "Invitation: Minted × Aftermorphe") {
		t.Fatalf("preview: %d %v", resp.StatusCode, out["subject"])
	}

	resp, out = e.do(t, "POST", "/api/google/meet", book, true)
	if resp.StatusCode != 200 || out["meetLink"] != "https://meet.google.com/ev1" {
		t.Fatalf("book: %d %v", resp.StatusCode, out)
	}
	if sub := subjectOf(f.mails[0]); !strings.HasSuffix(sub, "London time") {
		t.Fatalf("invite should lead with the client's time: %q", sub)
	}
	if f.updates[0] != "none" || len(f.mails) != 1 {
		t.Fatalf("branded invite must replace Google's: %v %d", f.updates, len(f.mails))
	}
	if m := f.mails[0]; !strings.Contains(m, "text/calendar; charset=UTF-8; method=REQUEST") || !strings.Contains(m, "text/html") || !strings.Contains(m, "invite.ics") || !strings.Contains(m, "To: riya@minted.in") {
		t.Fatalf("invite mail:\n%s", m[:600])
	}

	// Same slot (and an overlapping one) for another client is refused.
	other := map[string]any{"title": "Tallyfield call", "date": day, "time": "11:15", "minutes": 30, "attendees": []string{"x@tally.in"}}
	resp, out = e.do(t, "POST", "/api/google/meet", other, true)
	if resp.StatusCode != http.StatusConflict || !strings.Contains(out["error"].(string), "already booked") || len(out["conflicts"].([]any)) != 1 {
		t.Fatalf("double booking: %d %v", resp.StatusCode, out)
	}
	if len(f.events) != 1 {
		t.Fatal("nothing must be created on a clash")
	}

	// Slots show 11:00 taken and 11:30 free.
	resp, out = e.do(t, "GET", "/api/calendar/slots?date="+day+"&minutes=30", nil, true)
	taken := map[string]bool{}
	for _, s := range out["slots"].([]any) {
		m := s.(map[string]any)
		taken[m["time"].(string)] = !m["free"].(bool)
	}
	if resp.StatusCode != 200 || !taken["11:00"] || taken["11:30"] {
		t.Fatalf("slots: %v", taken)
	}

	// Move it to 11:30: no clash with itself, guest gets the new time.
	resp, out = e.do(t, "POST", "/api/calendar/ev1/move", map[string]any{"date": day, "time": "11:15", "message": "Running late"}, true)
	if resp.StatusCode != 200 || len(f.mails) != 2 || !strings.HasPrefix(subjectOf(f.mails[1]), "New time: Minted × Aftermorphe") {
		t.Fatalf("move: %d %v", resp.StatusCode, out)
	}

	// Calendar list.
	resp, out = e.do(t, "GET", "/api/calendar?from="+day+"&to="+time.Now().In(agencyLoc()).AddDate(0, 0, 3).Format("2006-01-02"), nil, true)
	if resp.StatusCode != 200 || len(out["events"].([]any)) != 1 || out["events"].([]any)[0].(map[string]any)["private"].(map[string]any)["amGuest"] != "Riya Sen" {
		t.Fatalf("list: %d %v", resp.StatusCode, out)
	}

	// Cancel: deleted quietly, our cancellation goes with METHOD:CANCEL.
	resp, out = e.do(t, "POST", "/api/calendar/ev1/cancel", map[string]any{"message": "Something urgent came up."}, true)
	if resp.StatusCode != 200 || len(f.events) != 0 || len(f.mails) != 3 || !strings.Contains(f.mails[2], "method=CANCEL") {
		t.Fatalf("cancel: %d %v", resp.StatusCode, out)
	}

	// Now the slot is free again; if the invite can't be sent nothing stays booked.
	f.failMail = true
	resp, _ = e.do(t, "POST", "/api/google/meet", other, true)
	if resp.StatusCode == 200 || len(f.events) != 0 {
		t.Fatalf("failed invite must not leave an event: %d %d", resp.StatusCode, len(f.events))
	}
	f.failMail = false

	// Google's own invite when asked for.
	other["style"] = "google"
	if resp, _ = e.do(t, "POST", "/api/google/meet", other, true); resp.StatusCode != 200 || f.updates[len(f.updates)-1] != "all" {
		t.Fatalf("google style: %d %v", resp.StatusCode, f.updates)
	}

	// Past times are refused.
	if resp, _ = e.do(t, "POST", "/api/google/meet", map[string]any{"title": "x", "date": "2020-01-01", "time": "10:00"}, true); resp.StatusCode != 400 {
		t.Fatalf("past: %d", resp.StatusCode)
	}
}

func subjectOf(raw string) string {
	i := strings.Index(raw, "Subject: ")
	if i < 0 {
		return ""
	}
	line := raw[i+9:]
	line = line[:strings.Index(line, "\r\n")]
	if strings.HasPrefix(line, "=?UTF-8?B?") {
		b, _ := base64.StdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(line, "=?UTF-8?B?"), "?="))
		return string(b)
	}
	return line
}
