package meetings

import (
	"strings"
	"testing"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
)

var ist, _ = time.LoadLocation("Asia/Kolkata")

func ev(id, title, start, end string, busy bool) google.Event {
	return google.Event{ID: id, Title: title, Start: start, End: end, Busy: busy}
}

func TestConflictsAndSlots(t *testing.T) {
	evs := []google.Event{
		ev("a", "Minted × Aftermorphe", "2026-12-10T11:00:00+05:30", "2026-12-10T11:30:00+05:30", true),
		ev("b", "Focus (free)", "2026-12-10T14:00:00+05:30", "2026-12-10T15:00:00+05:30", false),
		{ID: "c", Title: "Holiday", Start: "2026-12-10", End: "2026-12-11", AllDay: true},
	}
	at := func(h, m int) time.Time { return time.Date(2026, 12, 10, h, m, 0, 0, ist) }
	if c := Conflicts(evs, at(11, 15), at(11, 45), ""); len(c) != 1 || c[0].ID != "a" {
		t.Fatalf("overlap must clash: %v", c)
	}
	if c := Conflicts(evs, at(11, 30), at(12, 0), ""); len(c) != 0 {
		t.Fatal("back-to-back is fine")
	}
	if c := Conflicts(evs, at(10, 45), at(11, 15), "a"); len(c) != 0 {
		t.Fatal("moving an event ignores itself")
	}
	if c := Conflicts(evs, at(14, 0), at(14, 30), ""); len(c) != 0 {
		t.Fatal("free and all-day events don't block")
	}
	sl := Slots(evs, at(0, 0), 30, ist, at(9, 0), "")
	if sl[0].Time != "10:00" || sl[len(sl)-1].Time != "18:30" {
		t.Fatalf("hours: %v … %v", sl[0], sl[len(sl)-1])
	}
	for _, s := range sl {
		if s.Time == "11:00" && (s.Free || s.Clash != "Minted × Aftermorphe") {
			t.Fatalf("11:00 must be taken: %+v", s)
		}
		if s.Time == "11:30" && !s.Free {
			t.Fatal("11:30 is free")
		}
	}
	// A 45-minute call steps by 15 and 10:45 clashes with 11:00.
	for _, s := range Slots(evs, at(0, 0), 45, ist, at(9, 0), "") {
		if s.Time == "10:15" && !s.Free || s.Time == "10:30" && s.Free {
			t.Fatalf("45 min: %+v", s)
		}
	}
	// Past slots are closed.
	if s := Slots(nil, at(0, 0), 30, ist, at(12, 0), ""); s[0].Free || !s[0].Past {
		t.Fatal("past slots must not be offered")
	}
}

func TestEmailAndInvite(t *testing.T) {
	d := Details{Kind: Invite, Title: "Aftermorphe × <Minted>", Agenda: "Goals\n- Budget\nNext steps", GuestName: "Riya Sen",
		Guests: []google.Guest{{Email: "riya@minted.in", Name: "Riya Sen"}}, Host: "Sagnik", HostEmail: "hi@aftermorphe.com", Business: "Aftermorphe",
		Website: "https://aftermorphe.com", Start: time.Date(2026, 12, 10, 11, 0, 0, 0, ist), Minutes: 30, TZ: "Asia/Kolkata", GuestTZ: "Europe/London",
		MeetLink: "https://meet.google.com/abc-defg-hij", UID: "e1@google.com"}
	h := d.HTML()
	for _, want := range []string{"Meeting confirmed", "Hi Riya,", "Aftermorphe × &lt;Minted&gt;", "Thursday, 10 December 2026", "5:30 am – 6:00 am", "London time (GMT+0)", "That’s 11:00 am – 11:30 am in India (IST)", "Join with Google Meet", "Budget", "Warm regards"} {
		if !strings.Contains(h, want) {
			t.Errorf("html lacks %q", want)
		}
	}
	if strings.Contains(h, "<Minted>") {
		t.Fatal("title must be escaped")
	}
	if d.Subject() != "Invitation: Aftermorphe × <Minted>, Thu 10 Dec at 5:30 am London time" {
		t.Fatalf("subject %q", d.Subject())
	}
	// A guest in India sees India time only.
	in := d
	in.GuestTZ = "Asia/Kolkata"
	if h := in.HTML(); !strings.Contains(h, "11:00 am – 11:30 am") || strings.Contains(h, "in India (IST)") || in.Subject() != "Invitation: Aftermorphe × <Minted>, Thu 10 Dec at 11:00 am IST" {
		t.Fatalf("india guest: %s", in.Subject())
	}
	// A New York guest's date can be the day before.
	ny := d
	ny.GuestTZ, ny.Start = "America/New_York", time.Date(2026, 12, 10, 9, 0, 0, 0, ist)
	if h := ny.HTML(); !strings.Contains(h, "Wednesday, 9 December 2026") || !strings.Contains(h, "10:30 pm – 11:00 pm") || !strings.Contains(h, "That’s Thursday, 10 December 2026, 9:00 am – 9:30 am") {
		t.Fatal("new york guest")
	}
	ics, method := d.ICS(time.Date(2026, 12, 9, 10, 0, 0, 0, time.UTC))
	for _, want := range []string{"METHOD:REQUEST", "UID:e1@google.com", "DTSTART:20261210T053000Z", "DTEND:20261210T060000Z", "ATTENDEE;CN=Riya Sen", "mailto:riya@minted.in", "ORGANIZER;CN=Sagnik · Aftermorphe:mailto:hi@aftermorphe.com", "SUMMARY:Aftermorphe × <Minted>"} {
		if !strings.Contains(strings.ReplaceAll(ics, "\r\n ", ""), want) {
			t.Errorf("ics lacks %q:\n%s", want, ics)
		}
	}
	if method != "REQUEST" {
		t.Fatal(method)
	}
	for _, l := range strings.Split(ics, "\r\n") {
		if len(l) > 75 {
			t.Fatalf("unfolded line: %q", l)
		}
	}
	d.Kind, d.Message, d.Sequence = Cancel, "Something urgent came up.", 1
	if h := d.HTML(); !strings.Contains(h, "Meeting cancelled") || !strings.Contains(h, "Something urgent came up.") || strings.Contains(h, "Join with Google Meet") {
		t.Fatal("cancel email")
	}
	if ics, m := d.ICS(time.Now()); m != "CANCEL" || !strings.Contains(ics, "STATUS:CANCELLED") || !strings.Contains(ics, "SEQUENCE:1") {
		t.Fatal("cancel ics")
	}
	d.Kind, d.OldStart = Update, time.Date(2026, 12, 9, 16, 0, 0, 0, ist)
	if h := d.HTML(); !strings.Contains(h, "New time") || !strings.Contains(h, "line-through") || !strings.Contains(h, "Wednesday, 9 December 2026") {
		t.Fatal("update email")
	}
}
