// Package meetings holds what Studio needs around client calls: the designed
// invitation, reschedule and cancellation emails, the calendar invite (.ics)
// that goes with them, and the checks that keep two calls out of one slot.
package meetings

import (
	"fmt"
	"html"
	"sort"
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	tzpkg "github.com/aftermorphe/aftermorphe-studio/internal/tz"
)

// Kinds of email.
const (
	Invite = "invite"
	Update = "update"
	Cancel = "cancel"
)

// Details describe one email about a call.
type Details struct {
	Kind      string
	Title     string
	Agenda    string
	Message   string // a personal note (used for reschedules and cancellations)
	GuestName string
	Guests    []google.Guest
	Host      string // who's sending, e.g. "Sagnik"
	HostEmail string
	Business  string
	Website   string
	Phone     string
	Start     time.Time
	Minutes   int
	TZ        string // the agency's time zone
	GuestTZ   string // the guest's, when it's different
	MeetLink  string
	OldStart  time.Time // for a reschedule
	UID       string
	Sequence  int
}

func (d Details) loc(tz string) *time.Location {
	if l, err := time.LoadLocation(tz); err == nil && tz != "" {
		return l
	}
	l, err := time.LoadLocation("Asia/Kolkata")
	if err != nil {
		return time.FixedZone("IST", 19800)
	}
	return l
}

func (d Details) end() time.Time { return d.Start.Add(time.Duration(d.mins()) * time.Minute) }
func (d Details) mins() int {
	if d.Minutes <= 0 {
		return 30
	}
	return d.Minutes
}

// ZoneName is a readable name and GMT offset for a zone at a moment.
func ZoneName(tz string, at time.Time) string {
	name := ""
	if z, ok := tzpkg.Get(tz); ok {
		name = z.City
	}
	if name == "" {
		name = strings.ReplaceAll(tz[strings.LastIndex(tz, "/")+1:], "_", " ")
	}
	_, off := at.Zone()
	sign := "+"
	if off < 0 {
		sign, off = "-", -off
	}
	g := fmt.Sprintf("GMT%s%d", sign, off/3600)
	if m := off % 3600 / 60; m != 0 {
		g += fmt.Sprintf(":%02d", m)
	}
	if tz == "Asia/Kolkata" || tz == "Asia/Calcutta" {
		return "India Standard Time (" + g + ")"
	}
	if tz == "UTC" {
		return "UTC"
	}
	return name + " time (" + g + ")"
}

// short is a brief zone name for subjects: "IST", "London time".
func short(tz string) string {
	if tz == "Asia/Kolkata" || tz == "Asia/Calcutta" || tz == "" {
		return "IST"
	}
	if z, ok := tzpkg.Get(tz); ok {
		if tz == "UTC" {
			return "UTC"
		}
		return z.City + " time"
	}
	return strings.ReplaceAll(tz[strings.LastIndex(tz, "/")+1:], "_", " ") + " time"
}

// guestFirst says whether to lead with the guest's local time.
func (d Details) guestFirst() bool {
	return d.GuestTZ != "" && d.GuestTZ != d.TZ && !(d.GuestTZ == "Asia/Calcutta" && d.TZ == "Asia/Kolkata")
}

func clock(t time.Time) string { return strings.ToLower(t.Format("3:04 PM")) }

// When is the date and time line, e.g. "Wednesday, 10 December 2026" and
// "11:00 am – 11:30 am".
func (d Details) when(start time.Time, tz string) (string, string, string) {
	l := d.loc(tz)
	s, e := start.In(l), start.Add(time.Duration(d.mins())*time.Minute).In(l)
	return s.Format("Monday, 2 January 2006"), clock(s) + " – " + clock(e), ZoneName(tz, s)
}

func length(m int) string {
	switch {
	case m < 60:
		return fmt.Sprintf("%d minutes", m)
	case m == 60:
		return "1 hour"
	case m%60 == 0:
		return fmt.Sprintf("%d hours", m/60)
	default:
		return fmt.Sprintf("%d hr %d min", m/60, m%60)
	}
}

func first(name string) string {
	if f := strings.Fields(name); len(f) > 0 {
		return f[0]
	}
	return ""
}

func (d Details) greeting() string {
	if n := first(d.GuestName); n != "" {
		return "Hi " + n + ","
	}
	if len(d.Guests) == 1 && first(d.Guests[0].Name) != "" {
		return "Hi " + first(d.Guests[0].Name) + ","
	}
	return "Hello,"
}

func (d Details) host() string {
	if d.Host != "" {
		return d.Host
	}
	return d.biz()
}
func (d Details) biz() string {
	if d.Business != "" {
		return d.Business
	}
	return "Aftermorphe"
}

// Subject of the email.
func (d Details) Subject() string {
	z := d.TZ
	if d.guestFirst() {
		z = d.GuestTZ
	}
	date := d.Start.In(d.loc(z)).Format("Mon 2 Jan")
	t := clock(d.Start.In(d.loc(z))) + " " + short(z)
	switch d.Kind {
	case Cancel:
		return "Cancelled: " + d.Title + " (" + date + ")"
	case Update:
		return "New time: " + d.Title + ", " + date + " at " + t
	}
	return "Invitation: " + d.Title + ", " + date + " at " + t
}

const (
	cInk   = "#141312"
	cMute  = "#6f6a62"
	cLine  = "#e8e2d6"
	cPaper = "#ffffff"
	cBg    = "#f4f1ea"
	cYel   = "#FFD84D"
)

func esc(s string) string { return html.EscapeString(s) }

// paragraphs turns text into paragraphs, or a list when it has several lines.
func paragraphs(s string, style string) string {
	var lines []string
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r", ""), "\n") {
		if l = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(l), "-•*")); l != "" {
			lines = append(lines, l)
		}
	}
	if len(lines) == 0 {
		return ""
	}
	if len(lines) == 1 {
		return `<p style="margin:0;` + style + `">` + esc(lines[0]) + `</p>`
	}
	var b strings.Builder
	b.WriteString(`<table role="presentation" cellpadding="0" cellspacing="0" border="0" width="100%">`)
	for _, l := range lines {
		b.WriteString(`<tr><td valign="top" style="width:18px;padding:0 0 8px;color:` + cInk + `;font-size:15px;line-height:22px">&#8226;</td><td style="padding:0 0 8px;` + style + `">` + esc(l) + `</td></tr>`)
	}
	b.WriteString(`</table>`)
	return b.String()
}

func row(label, value, sub string, strike bool) string {
	v := esc(value)
	if strike {
		v = `<span style="text-decoration:line-through;color:` + cMute + `">` + v + `</span>`
	}
	if sub != "" {
		v += `<br><span style="font-size:13px;line-height:20px;color:` + cMute + `">` + sub + `</span>`
	}
	return `<tr><td valign="top" style="padding:14px 0;border-top:1px solid ` + cLine + `;width:110px;font-size:11px;line-height:20px;letter-spacing:1.2px;text-transform:uppercase;color:` + cMute + `;font-weight:600">` + esc(label) + `</td>` +
		`<td valign="top" style="padding:14px 0;border-top:1px solid ` + cLine + `;font-size:15px;line-height:22px;color:` + cInk + `;font-weight:600">` + v + `</td></tr>`
}

// HTML is the designed email. It uses tables and inline styles so it looks
// the same in Gmail, Outlook and Apple Mail, and reads well without images.
// primary is the zone the email leads with: the guest's when it's known
// and different from the agency's.
func (d Details) primary() string {
	if d.guestFirst() {
		return d.GuestTZ
	}
	return d.TZ
}

// ourTime is the agency's time when the email leads with the guest's.
func (d Details) ourTime(date string) string {
	if !d.guestFirst() {
		return ""
	}
	od, ot, oz := d.when(d.Start, d.TZ)
	if od != date {
		ot = od + ", " + ot
	}
	if d.TZ == "Asia/Kolkata" {
		return "That’s " + ot + " in India (IST)"
	}
	return "That’s " + ot + " " + oz
}

func (d Details) HTML() string {
	date, times, zone := d.when(d.Start, d.primary())
	var eyebrow, eyeBg, eyeFg, title, lead, pre string
	switch d.Kind {
	case Cancel:
		eyebrow, eyeBg, eyeFg = "Meeting cancelled", "#fde4e1", "#9b2c22"
		title = d.Title
		lead = "We’ve had to cancel our call. We’re sorry for the change and would love to find another time that works for you."
		pre = "Our call on " + date + " has been cancelled."
	case Update:
		eyebrow, eyeBg, eyeFg = "New time", "#fff1c2", "#7a5a00"
		title = d.Title
		lead = "We’ve moved our call to a new time. The updated invitation is attached, so your calendar will update when you accept it."
		pre = "Our call has moved to " + date + ", " + times + "."
	default:
		eyebrow, eyeBg, eyeFg = "Meeting confirmed", "#dff2e3", "#1f6b35"
		title = d.Title
		lead = "Thank you for making time to speak with us. Your call is booked, and the details are below. Accept the attached invitation to add it to your calendar."
		pre = date + ", " + times + ". " + "Details and joining link inside."
	}
	var rows strings.Builder
	if d.Kind == Update && !d.OldStart.IsZero() {
		od, ot, _ := d.when(d.OldStart, d.primary())
		rows.WriteString(row("Was", od+", "+ot, "", true))
	}
	sub := esc(zone)
	if o := d.ourTime(date); o != "" && d.Kind != Cancel {
		sub += "<br>" + esc(o)
	}
	rows.WriteString(row("Date", date, "", d.Kind == Cancel))
	rows.WriteString(row("Time", times, sub, d.Kind == Cancel))
	rows.WriteString(row("Length", length(d.mins()), "", d.Kind == Cancel))
	if d.Kind != Cancel {
		if d.MeetLink != "" {
			rows.WriteString(row("Where", "Google Meet", `<a href="`+esc(d.MeetLink)+`" style="color:`+cInk+`;text-decoration:underline">`+esc(strings.TrimPrefix(d.MeetLink, "https://"))+`</a>`, false))
		} else {
			rows.WriteString(row("Where", "We’ll call you", "", false))
		}
	}
	var guests []string
	for _, g := range d.Guests {
		if g.Name != "" {
			guests = append(guests, esc(g.Name))
		} else {
			guests = append(guests, esc(g.Email))
		}
	}
	if len(guests) > 0 {
		rows.WriteString(row("With", d.host()+", "+d.biz(), strings.Join(guests, ", "), false))
	}

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html><html lang="en"><head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light only"><meta name="supported-color-schemes" content="light"><title>` + esc(d.Subject()) + `</title></head>`)
	b.WriteString(`<body style="margin:0;padding:0;background:` + cBg + `;-webkit-text-size-adjust:100%;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Helvetica,Arial,sans-serif">`)
	b.WriteString(`<div style="display:none;max-height:0;overflow:hidden;opacity:0;color:transparent">` + esc(pre) + `&#8199;&#65279;&#847;&#8199;&#65279;&#847;</div>`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="background:` + cBg + `"><tr><td align="center" style="padding:32px 16px">`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="max-width:600px">`)
	// wordmark
	b.WriteString(`<tr><td style="padding:0 4px 20px"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td style="width:28px;height:28px;background:` + cInk + `;border-radius:8px;text-align:center;vertical-align:middle;color:` + cYel + `;font-weight:800;font-size:15px;line-height:28px">A</td><td style="padding-left:10px;font-size:13px;letter-spacing:3.5px;font-weight:800;color:` + cInk + `">` + esc(strings.ToUpper(d.biz())) + `</td></tr></table></td></tr>`)
	// card
	b.WriteString(`<tr><td style="background:` + cPaper + `;border:1px solid ` + cLine + `;border-radius:18px;overflow:hidden">`)
	b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0"><tr><td style="height:6px;background:` + cYel + `;font-size:0;line-height:0">&nbsp;</td></tr>`)
	b.WriteString(`<tr><td style="padding:32px 36px 8px">`)
	b.WriteString(`<span style="display:inline-block;background:` + eyeBg + `;color:` + eyeFg + `;font-size:12px;font-weight:700;letter-spacing:.4px;padding:5px 12px;border-radius:999px">` + esc(eyebrow) + `</span>`)
	b.WriteString(`<h1 style="margin:18px 0 0;font-size:26px;line-height:32px;color:` + cInk + `;font-weight:800;letter-spacing:-.3px">` + esc(title) + `</h1>`)
	b.WriteString(`<p style="margin:20px 0 0;font-size:15px;line-height:24px;color:` + cInk + `">` + esc(d.greeting()) + `</p>`)
	b.WriteString(`<p style="margin:10px 0 0;font-size:15px;line-height:24px;color:#3b3833">` + esc(lead) + `</p>`)
	if m := strings.TrimSpace(d.Message); m != "" && d.Kind != Invite {
		b.WriteString(`<table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0" style="margin-top:18px"><tr><td style="border-left:3px solid ` + cYel + `;background:#faf7f0;padding:14px 16px;border-radius:0 10px 10px 0">` + paragraphs(m, "font-size:15px;line-height:23px;color:"+cInk) + `</td></tr></table>`)
	}
	b.WriteString(`</td></tr>`)
	// details
	b.WriteString(`<tr><td style="padding:16px 36px 0"><table role="presentation" width="100%" cellpadding="0" cellspacing="0" border="0">` + rows.String() + `<tr><td colspan="2" style="border-top:1px solid ` + cLine + `;font-size:0;line-height:0">&nbsp;</td></tr></table></td></tr>`)
	// button
	if d.Kind != Cancel && d.MeetLink != "" {
		b.WriteString(`<tr><td style="padding:22px 36px 0"><table role="presentation" cellpadding="0" cellspacing="0" border="0"><tr><td style="background:` + cInk + `;border-radius:999px"><a href="` + esc(d.MeetLink) + `" style="display:inline-block;padding:14px 28px;font-size:15px;font-weight:700;color:#ffffff;text-decoration:none">Join with Google Meet &rarr;</a></td></tr></table></td></tr>`)
	}
	// agenda
	if a := paragraphs(d.Agenda, "font-size:15px;line-height:23px;color:#3b3833"); a != "" && d.Kind != Cancel {
		b.WriteString(`<tr><td style="padding:28px 36px 0"><p style="margin:0 0 10px;font-size:11px;letter-spacing:1.2px;text-transform:uppercase;color:` + cMute + `;font-weight:600">What we’ll cover</p>` + a + `</td></tr>`)
	}
	// close
	closing := "Need a different time? Just reply to this email and we’ll find another slot."
	if d.Kind == Cancel {
		closing = "Reply to this email with a couple of times that suit you, and we’ll send a new invitation."
	}
	b.WriteString(`<tr><td style="padding:28px 36px 34px"><p style="margin:0;font-size:15px;line-height:24px;color:#3b3833">` + esc(closing) + `</p>`)
	b.WriteString(`<p style="margin:22px 0 0;font-size:15px;line-height:24px;color:` + cInk + `">Warm regards,<br><strong>` + esc(d.host()) + `</strong><br><span style="color:` + cMute + `">` + esc(d.biz()) + `</span></p></td></tr>`)
	b.WriteString(`</table></td></tr>`)
	// footer
	var foot []string
	foot = append(foot, esc(d.biz()))
	if d.Website != "" {
		foot = append(foot, `<a href="`+esc(d.Website)+`" style="color:`+cMute+`">`+esc(strings.TrimSuffix(strings.TrimPrefix(strings.TrimPrefix(d.Website, "https://"), "http://"), "/"))+`</a>`)
	}
	if d.Phone != "" {
		foot = append(foot, esc(d.Phone))
	}
	note := "A calendar invitation (invite.ics) is attached for Google, Outlook and Apple Calendar."
	if d.Kind == Cancel {
		note = "The attached file removes the call from your calendar."
	}
	b.WriteString(`<tr><td style="padding:20px 8px 0;font-size:12px;line-height:19px;color:` + cMute + `;text-align:center">` + strings.Join(foot, " &nbsp;·&nbsp; ") + `<br>` + esc(note) + `</td></tr>`)
	b.WriteString(`</table></td></tr></table></body></html>`)
	return b.String()
}

// Text is the plain-text version.
func (d Details) Text() string {
	date, times, zone := d.when(d.Start, d.primary())
	var b strings.Builder
	b.WriteString(d.greeting() + "\n\n")
	switch d.Kind {
	case Cancel:
		b.WriteString("We’ve had to cancel our call, " + d.Title + ", on " + date + " at " + times + ". We’re sorry for the change.\n")
	case Update:
		b.WriteString("We’ve moved our call, " + d.Title + ", to a new time.\n")
	default:
		b.WriteString("Thank you for making time to speak with us. Your call is booked.\n")
	}
	if m := strings.TrimSpace(d.Message); m != "" && d.Kind != Invite {
		b.WriteString("\n" + m + "\n")
	}
	if d.Kind != Cancel {
		b.WriteString("\n" + d.Title + "\nDate: " + date + "\nTime: " + times + " " + zone + "\n")
		if o := d.ourTime(date); o != "" {
			b.WriteString("      (" + o + ")\n")
		}
		b.WriteString("Length: " + length(d.mins()) + "\n")
		if d.MeetLink != "" {
			b.WriteString("Join: " + d.MeetLink + "\n")
		}
		if a := strings.TrimSpace(d.Agenda); a != "" {
			b.WriteString("\nWhat we’ll cover:\n" + a + "\n")
		}
		b.WriteString("\nNeed a different time? Just reply to this email and we’ll find another slot.\n")
	} else {
		b.WriteString("\nReply with a couple of times that suit you, and we’ll send a new invitation.\n")
	}
	b.WriteString("\nWarm regards,\n" + d.host() + "\n" + d.biz() + "\n")
	if d.Website != "" {
		b.WriteString(d.Website + "\n")
	}
	return b.String()
}

func icsText(s string) string {
	return strings.NewReplacer("\\", "\\\\", ";", "\\;", ",", "\\,", "\r\n", "\\n", "\n", "\\n", "\r", "").Replace(s)
}

// fold breaks lines longer than 75 bytes, as the iCalendar format asks.
func fold(line string) string {
	if len(line) <= 75 {
		return line + "\r\n"
	}
	var b strings.Builder
	cur := 0
	for i, r := range line {
		n := len(string(r))
		if cur+n > 75 {
			b.WriteString("\r\n ")
			cur = 1
		}
		b.WriteString(line[i : i+n])
		cur += n
	}
	b.WriteString("\r\n")
	return b.String()
}

// ICS is the calendar invite: METHOD REQUEST for an invite or a new time,
// CANCEL to take it off the guest's calendar. UID must stay the same across
// all three so calendars treat them as one meeting.
func (d Details) ICS(now time.Time) (string, string) {
	method, status := "REQUEST", "CONFIRMED"
	if d.Kind == Cancel {
		method, status = "CANCEL", "CANCELLED"
	}
	u := "20060102T150405Z"
	desc := strings.TrimSpace(d.Agenda)
	if d.MeetLink != "" {
		desc = strings.TrimSpace(desc + "\n\nJoin with Google Meet: " + d.MeetLink)
	}
	lines := []string{"BEGIN:VCALENDAR", "PRODID:-//Aftermorphe//Studio//EN", "VERSION:2.0", "CALSCALE:GREGORIAN", "METHOD:" + method,
		"BEGIN:VEVENT", "UID:" + icsText(d.UID), "DTSTAMP:" + now.UTC().Format(u),
		"DTSTART:" + d.Start.UTC().Format(u), "DTEND:" + d.end().UTC().Format(u),
		fmt.Sprintf("SEQUENCE:%d", d.Sequence), "STATUS:" + status, "SUMMARY:" + icsText(d.Title)}
	if desc != "" {
		lines = append(lines, "DESCRIPTION:"+icsText(desc))
	}
	if d.MeetLink != "" {
		lines = append(lines, "LOCATION:"+icsText(d.MeetLink), "URL:"+d.MeetLink)
	}
	if d.HostEmail != "" {
		lines = append(lines, "ORGANIZER;CN="+icsText(d.host()+" · "+d.biz())+":mailto:"+d.HostEmail)
	}
	for _, g := range d.Guests {
		cn := g.Name
		if cn == "" {
			cn = g.Email
		}
		lines = append(lines, "ATTENDEE;CN="+icsText(cn)+";ROLE=REQ-PARTICIPANT;PARTSTAT=NEEDS-ACTION;RSVP=TRUE:mailto:"+g.Email)
	}
	lines = append(lines, "TRANSP:OPAQUE")
	if d.Kind != Cancel {
		lines = append(lines, "BEGIN:VALARM", "ACTION:DISPLAY", "DESCRIPTION:"+icsText(d.Title), "TRIGGER:-PT10M", "END:VALARM")
	}
	lines = append(lines, "END:VEVENT", "END:VCALENDAR")
	var b strings.Builder
	for _, l := range lines {
		b.WriteString(fold(l))
	}
	return b.String(), method
}

// ---- keeping slots free ----

func span(e google.Event) (time.Time, time.Time, bool) {
	s, err1 := time.Parse(time.RFC3339, e.Start)
	en, err2 := time.Parse(time.RFC3339, e.End)
	return s, en, err1 == nil && err2 == nil
}

// Conflicts are the busy events that overlap [start, end), leaving out the
// event being moved.
func Conflicts(evs []google.Event, start, end time.Time, ignore string) []google.Event {
	var out []google.Event
	for _, e := range evs {
		if !e.Busy || e.AllDay || (ignore != "" && e.ID == ignore) {
			continue
		}
		s, en, ok := span(e)
		if ok && s.Before(end) && en.After(start) {
			out = append(out, e)
		}
	}
	return out
}

// Slot is a start time on one day and whether it's free.
type Slot struct {
	Time  string `json:"time"` // HH:MM in the agency's zone
	Free  bool   `json:"free"`
	Past  bool   `json:"past,omitempty"`
	Clash string `json:"clash,omitempty"` // what's already booked then
}

// Working hours offered for client calls.
const (
	OpenHour  = 10
	CloseHour = 19
)

// Slots lists start times on day (in loc) from opening to closing time for a
// call of the given length, marking those that clash with a busy event or
// have already passed.
func Slots(evs []google.Event, day time.Time, minutes int, loc *time.Location, now time.Time, ignore string) []Slot {
	if minutes <= 0 {
		minutes = 30
	}
	step := 30
	if minutes%30 != 0 {
		step = 15
	}
	y, m, dd := day.Date()
	open := time.Date(y, m, dd, OpenHour, 0, 0, 0, loc)
	closeAt := time.Date(y, m, dd, CloseHour, 0, 0, 0, loc)
	var out []Slot
	for t := open; !t.Add(time.Duration(minutes) * time.Minute).After(closeAt); t = t.Add(time.Duration(step) * time.Minute) {
		sl := Slot{Time: t.Format("15:04"), Free: true}
		if t.Before(now.Add(10 * time.Minute)) {
			sl.Free, sl.Past = false, true
		}
		if c := Conflicts(evs, t, t.Add(time.Duration(minutes)*time.Minute), ignore); len(c) > 0 {
			sl.Free = false
			names := make([]string, 0, len(c))
			for _, e := range c {
				names = append(names, e.Title)
			}
			sort.Strings(names)
			sl.Clash = strings.Join(names, ", ")
		}
		out = append(out, sl)
	}
	return out
}
