// Package google connects Studio to one Google account (the agency's) with
// OAuth, and uses it to send Gmail, create Calendar events with Meet links,
// keep files in a Drive folder and export tables to Sheets.
//
// Only the refresh token is stored, in Secret Manager. Scopes are kept
// narrow: Drive access covers only files Studio itself created.
package google

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/textproto"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"
)

// Scopes requested at sign-in.
var Scopes = []string{
	"openid", "email",
	"https://www.googleapis.com/auth/gmail.send",
	"https://www.googleapis.com/auth/calendar.events",
	"https://www.googleapis.com/auth/drive.file",
}

// ErrNotConnected means no Google account is connected yet.
var ErrNotConnected = errors.New("Google isn't connected yet. Open Connections to sign in.")

// Token is what's stored: enough to get fresh access tokens.
type Token struct {
	Refresh     string    `json:"refresh_token"`
	Email       string    `json:"email"`
	Scopes      string    `json:"scope"`
	ConnectedAt time.Time `json:"connected_at"`
}

// TokenStore persists the token (Secret Manager in production).
type TokenStore interface {
	Load(ctx context.Context) (Token, error) // zero Token when none
	Save(ctx context.Context, t Token) error
}

// Client is the connection to Google.
type Client struct {
	ClientID, ClientSecret string
	RedirectURL            string
	Store                  TokenStore
	HTTP                   *http.Client

	// Base URLs, overridable in tests.
	AuthURL, TokenURL, RevokeURL, GmailURL, CalendarURL, DriveURL, UploadURL, SheetsURL string

	initOnce sync.Once
	mu       sync.Mutex
	tok      Token
	loaded   time.Time
	access   string
	expiry   time.Time
	folder   string
	folders  map[string]string // parent/name -> folder id, see EnsureFolder
}

// init fills in default base URLs. Every method that builds a request URL
// calls it first: building a URL from an empty base gives "/files?..." and the
// request fails with "unsupported protocol scheme".
func (c *Client) init() { c.initOnce.Do(c.setDefaults) }

func (c *Client) setDefaults() {
	def := func(p *string, v string) {
		if *p == "" {
			*p = v
		}
	}
	def(&c.AuthURL, "https://accounts.google.com/o/oauth2/v2/auth")
	def(&c.TokenURL, "https://oauth2.googleapis.com/token")
	def(&c.RevokeURL, "https://oauth2.googleapis.com/revoke")
	def(&c.GmailURL, "https://gmail.googleapis.com/gmail/v1")
	def(&c.CalendarURL, "https://www.googleapis.com/calendar/v3")
	def(&c.DriveURL, "https://www.googleapis.com/drive/v3")
	def(&c.UploadURL, "https://www.googleapis.com/upload/drive/v3")
	def(&c.SheetsURL, "https://sheets.googleapis.com/v4")
	if c.HTTP == nil {
		c.HTTP = &http.Client{Timeout: 60 * time.Second}
	}
}

// Configured reports whether a Google OAuth client is set up on the server.
func (c *Client) Configured() bool { return c != nil && c.ClientID != "" && c.ClientSecret != "" }

// AuthCodeURL is where to send the admin to approve access.
func (c *Client) AuthCodeURL(state string) string {
	c.init()
	q := url.Values{
		"client_id": {c.ClientID}, "redirect_uri": {c.RedirectURL}, "response_type": {"code"},
		"scope": {strings.Join(Scopes, " ")}, "access_type": {"offline"}, "prompt": {"consent"},
		"include_granted_scopes": {"true"}, "state": {state},
	}
	return c.AuthURL + "?" + q.Encode()
}

// NewState returns a random OAuth state value.
func NewState() string { b := make([]byte, 24); rand.Read(b); return hex.EncodeToString(b) }

type tokenResp struct {
	Access  string `json:"access_token"`
	Expires int    `json:"expires_in"`
	Refresh string `json:"refresh_token"`
	Scope   string `json:"scope"`
	IDToken string `json:"id_token"`
	Error   string `json:"error"`
	Desc    string `json:"error_description"`
}

func (c *Client) postToken(ctx context.Context, form url.Values) (tokenResp, error) {
	c.init()
	form.Set("client_id", c.ClientID)
	form.Set("client_secret", c.ClientSecret)
	req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.TokenURL, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	res, err := c.HTTP.Do(req)
	if err != nil {
		return tokenResp{}, fmt.Errorf("google sign-in: %w", err)
	}
	defer res.Body.Close()
	var t tokenResp
	_ = json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&t)
	if res.StatusCode != 200 || t.Access == "" {
		if t.Error == "invalid_grant" {
			return t, errors.New("Google access was revoked or expired. Reconnect Google in Connections.")
		}
		return t, fmt.Errorf("google sign-in failed: %s %s", t.Error, t.Desc)
	}
	return t, nil
}

// emailFromIDToken reads the email claim. The token came straight from
// Google's token endpoint over TLS, so its signature needn't be re-checked.
func emailFromIDToken(id string) string {
	parts := strings.Split(id, ".")
	if len(parts) < 2 {
		return ""
	}
	b, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return ""
	}
	var cl struct{ Email string }
	_ = json.Unmarshal(b, &cl)
	return cl.Email
}

// Exchange finishes sign-in: trades the code for tokens and stores them.
func (c *Client) Exchange(ctx context.Context, code string) (Token, error) {
	t, err := c.postToken(ctx, url.Values{"code": {code}, "grant_type": {"authorization_code"}, "redirect_uri": {c.RedirectURL}})
	if err != nil {
		return Token{}, err
	}
	if t.Refresh == "" {
		return Token{}, errors.New("Google didn't return long-term access. Remove Aftermorphe Studio at myaccount.google.com/permissions and connect again.")
	}
	tok := Token{Refresh: t.Refresh, Email: emailFromIDToken(t.IDToken), Scopes: t.Scope, ConnectedAt: time.Now().UTC()}
	if err := c.Store.Save(ctx, tok); err != nil {
		return Token{}, fmt.Errorf("saving the Google connection: %w", err)
	}
	c.mu.Lock()
	c.tok, c.loaded, c.access, c.expiry, c.folder, c.folders = tok, time.Now(), t.Access, time.Now().Add(time.Duration(t.Expires)*time.Second), "", nil
	c.mu.Unlock()
	return tok, nil
}

// Status returns the connected account, if any.
func (c *Client) Status(ctx context.Context) (Token, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.loadLocked(ctx)
}

func (c *Client) loadLocked(ctx context.Context) (Token, error) {
	if time.Since(c.loaded) < time.Minute {
		return c.tok, nil
	}
	t, err := c.Store.Load(ctx)
	if err != nil {
		return c.tok, err
	}
	if t.Refresh != c.tok.Refresh {
		c.access, c.folder, c.folders = "", "", nil
	}
	c.tok, c.loaded = t, time.Now()
	return t, nil
}

// Disconnect revokes access at Google and forgets the token.
func (c *Client) Disconnect(ctx context.Context) error {
	c.init()
	c.mu.Lock()
	tok, _ := c.loadLocked(ctx)
	c.mu.Unlock()
	if tok.Refresh != "" {
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, c.RevokeURL, strings.NewReader(url.Values{"token": {tok.Refresh}}.Encode()))
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		if res, err := c.HTTP.Do(req); err == nil {
			_ = res.Body.Close()
		}
	}
	if err := c.Store.Save(ctx, Token{}); err != nil {
		return err
	}
	c.mu.Lock()
	c.tok, c.loaded, c.access, c.folder, c.folders = Token{}, time.Now(), "", "", nil
	c.mu.Unlock()
	return nil
}

func (c *Client) accessToken(ctx context.Context) (string, Token, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	tok, err := c.loadLocked(ctx)
	if err != nil {
		return "", tok, err
	}
	if tok.Refresh == "" {
		return "", tok, ErrNotConnected
	}
	if c.access != "" && time.Until(c.expiry) > time.Minute {
		return c.access, tok, nil
	}
	t, err := c.postToken(ctx, url.Values{"refresh_token": {tok.Refresh}, "grant_type": {"refresh_token"}})
	if err != nil {
		return "", tok, err
	}
	c.access, c.expiry = t.Access, time.Now().Add(time.Duration(t.Expires)*time.Second)
	return c.access, tok, nil
}

// APIError is an error answer from a Google API.
type APIError struct {
	Status  int
	Message string
}

func (e *APIError) Error() string { return fmt.Sprintf("Google said: %s", e.Message) }

func (c *Client) call(ctx context.Context, method, u string, body io.Reader, ctype string, out any) error {
	c.init()
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, method, u, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if ctype != "" {
		req.Header.Set("Content-Type", ctype)
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return fmt.Errorf("google: %w", err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if res.StatusCode/100 != 2 {
		var e struct {
			Error struct{ Message string } `json:"error"`
		}
		_ = json.Unmarshal(b, &e)
		msg := e.Error.Message
		if msg == "" {
			msg = res.Status
		}
		if res.StatusCode == 403 && strings.Contains(msg, "has not been used") {
			msg = "this Google API isn't enabled in the Cloud project yet"
		}
		return &APIError{Status: res.StatusCode, Message: msg}
	}
	if out != nil && len(b) > 0 {
		return json.Unmarshal(b, out)
	}
	return nil
}

func (c *Client) callJSON(ctx context.Context, method, u string, in, out any) error {
	var body io.Reader
	if in != nil {
		b, _ := json.Marshal(in)
		body = bytes.NewReader(b)
	}
	return c.call(ctx, method, u, body, "application/json", out)
}

// ---- Gmail ----

// Email is a plain-text message.
type Email struct {
	To      []string `json:"to"`
	Cc      []string `json:"cc"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
	// Optional: a designed HTML version (Body stays as the plain-text
	// fallback), a display name for From, and a calendar invite (.ics text
	// with its METHOD, e.g. REQUEST or CANCEL) that mail apps show as an
	// invitation card.
	HTML      string `json:"-"`
	FromName  string `json:"-"`
	Calendar  string `json:"-"`
	CalMethod string `json:"-"`
}

func b64lines(s string) string {
	e := base64.StdEncoding.EncodeToString([]byte(s))
	var b strings.Builder
	for len(e) > 76 {
		b.WriteString(e[:76] + "\r\n")
		e = e[76:]
	}
	b.WriteString(e)
	return b.String()
}

// body writes the MIME body: plain text alone, or HTML + text (+ invite).
func (m Email) body(b *strings.Builder) {
	text := strings.ReplaceAll(m.Body, "\n", "\r\n")
	if m.HTML == "" && m.Calendar == "" {
		b.WriteString("MIME-Version: 1.0\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		b.WriteString(b64lines(text))
		return
	}
	mix, alt := "mix-"+NewState()[:24], "alt-"+NewState()[:24]
	method := strings.ToUpper(strings.TrimSpace(m.CalMethod))
	if method == "" {
		method = "REQUEST"
	}
	b.WriteString("MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=\"" + mix + "\"\r\n\r\n")
	b.WriteString("--" + mix + "\r\nContent-Type: multipart/alternative; boundary=\"" + alt + "\"\r\n\r\n")
	b.WriteString("--" + alt + "\r\nContent-Type: text/plain; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64lines(text) + "\r\n")
	if m.HTML != "" {
		b.WriteString("--" + alt + "\r\nContent-Type: text/html; charset=UTF-8\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64lines(m.HTML) + "\r\n")
	}
	b.WriteString("--" + alt + "--\r\n")
	// The invite goes beside the message, not inside the alternatives: mail
	// apps show the last alternative they understand, so an invite in there
	// replaced the designed HTML with plain event text. As its own part it
	// still gives Gmail's Yes / No / Maybe card and Outlook's Accept button.
	if m.Calendar != "" {
		b.WriteString("--" + mix + "\r\nContent-Type: text/calendar; charset=UTF-8; method=" + method + "; name=\"invite.ics\"\r\nContent-Disposition: attachment; filename=\"invite.ics\"\r\nContent-Transfer-Encoding: base64\r\n\r\n" + b64lines(m.Calendar) + "\r\n")
	}
	b.WriteString("--" + mix + "--\r\n")
}

func hdr(s string) string { return strings.NewReplacer("\r", " ", "\n", " ").Replace(s) }

func encodeSubject(s string) string {
	s = hdr(s)
	for _, r := range s {
		if r > 127 {
			return "=?UTF-8?B?" + base64.StdEncoding.EncodeToString([]byte(s)) + "?="
		}
	}
	return s
}

func validAddr(a string) bool {
	a = strings.TrimSpace(a)
	at := strings.LastIndex(a, "@")
	return at > 0 && at < len(a)-3 && !strings.ContainsAny(a, " ,;<>\"\r\n") && strings.Contains(a[at:], ".")
}

// SendEmail sends from the connected account and returns Gmail's message id.
func (c *Client) SendEmail(ctx context.Context, m Email) (string, error) {
	c.init()
	var to, cc []string
	for _, a := range m.To {
		if a = strings.TrimSpace(a); a != "" {
			to = append(to, a)
		}
	}
	for _, a := range m.Cc {
		if a = strings.TrimSpace(a); a != "" {
			cc = append(cc, a)
		}
	}
	if len(to) == 0 {
		return "", errors.New("add at least one recipient")
	}
	for _, a := range append(to, cc...) {
		if !validAddr(a) {
			return "", fmt.Errorf("%q doesn't look like an email address", a)
		}
	}
	if strings.TrimSpace(m.Subject) == "" || strings.TrimSpace(m.Body) == "" {
		return "", errors.New("add a subject and a message")
	}
	_, tok, err := c.accessToken(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if tok.Email != "" {
		if n := strings.Trim(hdr(m.FromName), "\" <>"); n != "" {
			b.WriteString("From: " + encodeSubject(strings.ReplaceAll(n, "\"", "")) + " <" + hdr(tok.Email) + ">\r\n")
		} else {
			b.WriteString("From: " + hdr(tok.Email) + "\r\n")
		}
	}
	b.WriteString("To: " + strings.Join(to, ", ") + "\r\n")
	if len(cc) > 0 {
		b.WriteString("Cc: " + strings.Join(cc, ", ") + "\r\n")
	}
	b.WriteString("Subject: " + encodeSubject(m.Subject) + "\r\n")
	m.body(&b)
	var out struct{ ID string }
	err = c.callJSON(ctx, http.MethodPost, c.GmailURL+"/users/me/messages/send", map[string]string{"raw": base64.RawURLEncoding.EncodeToString([]byte(b.String()))}, &out)
	return out.ID, err
}

// ---- Calendar ----

// Meeting is a new calendar event.
type Meeting struct {
	Title       string    `json:"title"`
	Description string    `json:"description"`
	Start       time.Time `json:"start"`
	Minutes     int       `json:"minutes"`
	TimeZone    string    `json:"timeZone"`
	Attendees   []string  `json:"attendees"`
	Meet        bool      `json:"meet"`
	// Quiet stops Google sending its own invitation emails (Studio sends a
	// designed one with the invite attached instead).
	Quiet bool `json:"-"`
	// Names are guests' display names by email; Private is kept on the
	// event for Studio (lead, invite style, guest time zone).
	Names   map[string]string `json:"-"`
	Private map[string]string `json:"-"`
}

// Guest is someone invited to an event.
type Guest struct {
	Email    string `json:"email"`
	Name     string `json:"name,omitempty"`
	Response string `json:"response,omitempty"` // needsAction, accepted, declined, tentative
}

// Event is a calendar event as Studio shows it.
type Event struct {
	ID          string            `json:"id"`
	Title       string            `json:"title"`
	Description string            `json:"description,omitempty"`
	Start       string            `json:"start"`
	End         string            `json:"end"`
	AllDay      bool              `json:"allDay"`
	Link        string            `json:"link"`
	MeetLink    string            `json:"meetLink"`
	Attendees   []string          `json:"attendees"`
	Guests      []Guest           `json:"guests,omitempty"`
	Organizer   bool              `json:"organizer"` // the agency account organises it (so it can cancel it)
	Busy        bool              `json:"busy"`      // blocks the time (not marked "free", not declined)
	Status      string            `json:"status,omitempty"`
	ICalUID     string            `json:"iCalUID,omitempty"`
	Sequence    int               `json:"sequence,omitempty"`
	Private     map[string]string `json:"private,omitempty"`
}

type gEvent struct {
	ID           string `json:"id"`
	Summary      string `json:"summary"`
	Description  string `json:"description"`
	Status       string `json:"status"`
	Transparency string `json:"transparency"`
	ICalUID      string `json:"iCalUID"`
	Sequence     int    `json:"sequence"`
	HTMLLink     string `json:"htmlLink"`
	Hangout      string `json:"hangoutLink"`
	Start        struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"start"`
	End struct {
		DateTime string `json:"dateTime"`
		Date     string `json:"date"`
	} `json:"end"`
	Organizer struct {
		Email string `json:"email"`
		Self  bool   `json:"self"`
	} `json:"organizer"`
	Attendees []struct {
		Email          string `json:"email"`
		DisplayName    string `json:"displayName"`
		ResponseStatus string `json:"responseStatus"`
		Self           bool   `json:"self"`
	} `json:"attendees"`
	ExtendedProperties struct {
		Private map[string]string `json:"private"`
	} `json:"extendedProperties"`
}

func (g gEvent) event() Event {
	e := Event{ID: g.ID, Title: g.Summary, Description: g.Description, Link: g.HTMLLink, MeetLink: g.Hangout, Start: g.Start.DateTime, End: g.End.DateTime,
		Organizer: g.Organizer.Self || g.Organizer.Email == "", Status: g.Status, ICalUID: g.ICalUID, Sequence: g.Sequence, Private: g.ExtendedProperties.Private}
	if e.Start == "" {
		e.Start, e.End, e.AllDay = g.Start.Date, g.End.Date, true
	}
	e.Busy = !e.AllDay && g.Transparency != "transparent" && g.Status != "cancelled"
	for _, a := range g.Attendees {
		if a.Self {
			if a.ResponseStatus == "declined" {
				e.Busy = false
			}
			continue
		}
		e.Attendees = append(e.Attendees, a.Email)
		e.Guests = append(e.Guests, Guest{Email: a.Email, Name: a.DisplayName, Response: a.ResponseStatus})
	}
	return e
}

func sendUpdates(quiet bool) string {
	if quiet {
		return "none"
	}
	return "all"
}

// CreateMeeting adds an event to the primary calendar, invites attendees
// and (when asked) attaches a Google Meet link.
func (c *Client) CreateMeeting(ctx context.Context, m Meeting) (Event, error) {
	c.init()
	if strings.TrimSpace(m.Title) == "" {
		return Event{}, errors.New("add a title")
	}
	if m.Start.IsZero() {
		return Event{}, errors.New("pick a date and time")
	}
	if m.Minutes <= 0 || m.Minutes > 480 {
		m.Minutes = 30
	}
	if _, err := time.LoadLocation(m.TimeZone); err != nil || m.TimeZone == "" {
		m.TimeZone = "Asia/Kolkata"
	}
	var att []map[string]string
	for _, a := range m.Attendees {
		if a = strings.TrimSpace(a); a == "" {
			continue
		}
		if !validAddr(a) {
			return Event{}, fmt.Errorf("%q doesn't look like an email address", a)
		}
		g := map[string]string{"email": a}
		if n := strings.TrimSpace(m.Names[strings.ToLower(a)]); n != "" {
			g["displayName"] = n
		}
		att = append(att, g)
	}
	body := map[string]any{
		"summary": m.Title, "description": m.Description,
		"start": map[string]string{"dateTime": m.Start.Format(time.RFC3339), "timeZone": m.TimeZone},
		"end":   map[string]string{"dateTime": m.Start.Add(time.Duration(m.Minutes) * time.Minute).Format(time.RFC3339), "timeZone": m.TimeZone},
	}
	if len(att) > 0 {
		body["attendees"] = att
	}
	if len(m.Private) > 0 {
		body["extendedProperties"] = map[string]any{"private": m.Private}
	}
	if m.Meet {
		body["conferenceData"] = map[string]any{"createRequest": map[string]any{"requestId": NewState()[:20], "conferenceSolutionKey": map[string]string{"type": "hangoutsMeet"}}}
	}
	var g gEvent
	err := c.callJSON(ctx, http.MethodPost, c.CalendarURL+"/calendars/primary/events?conferenceDataVersion=1&sendUpdates="+sendUpdates(m.Quiet), body, &g)
	return g.event(), err
}

// Events lists events on the primary calendar between two times (recurring
// events expanded, cancelled ones left out).
func (c *Client) Events(ctx context.Context, from, to time.Time) ([]Event, error) {
	c.init()
	out := []Event{}
	page := ""
	for i := 0; i < 4; i++ {
		q := url.Values{"timeMin": {from.Format(time.RFC3339)}, "timeMax": {to.Format(time.RFC3339)}, "singleEvents": {"true"}, "orderBy": {"startTime"}, "maxResults": {"250"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var r struct {
			Items         []gEvent
			NextPageToken string `json:"nextPageToken"`
		}
		if err := c.callJSON(ctx, http.MethodGet, c.CalendarURL+"/calendars/primary/events?"+q.Encode(), nil, &r); err != nil {
			return nil, err
		}
		for _, g := range r.Items {
			if g.Status != "cancelled" {
				out = append(out, g.event())
			}
		}
		if page = r.NextPageToken; page == "" {
			break
		}
	}
	return out, nil
}

// Upcoming lists events on the primary calendar in the next days.
func (c *Client) Upcoming(ctx context.Context, days int) ([]Event, error) {
	now := time.Now()
	return c.Events(ctx, now, now.AddDate(0, 0, days))
}

// GetEvent reads one event.
func (c *Client) GetEvent(ctx context.Context, id string) (Event, error) {
	c.init()
	var g gEvent
	err := c.callJSON(ctx, http.MethodGet, c.CalendarURL+"/calendars/primary/events/"+url.PathEscape(id), nil, &g)
	return g.event(), err
}

// CancelEvent deletes an event; with quiet, Google sends guests nothing
// (Studio sends its own cancellation).
func (c *Client) CancelEvent(ctx context.Context, id string, quiet bool) error {
	c.init()
	return c.callJSON(ctx, http.MethodDelete, c.CalendarURL+"/calendars/primary/events/"+url.PathEscape(id)+"?sendUpdates="+sendUpdates(quiet), nil, nil)
}

// MoveEvent gives an event a new start and length.
func (c *Client) MoveEvent(ctx context.Context, id string, start time.Time, minutes int, tz string, quiet bool) (Event, error) {
	c.init()
	if minutes <= 0 || minutes > 480 {
		minutes = 30
	}
	if _, err := time.LoadLocation(tz); err != nil || tz == "" {
		tz = "Asia/Kolkata"
	}
	body := map[string]any{
		"start": map[string]string{"dateTime": start.Format(time.RFC3339), "timeZone": tz},
		"end":   map[string]string{"dateTime": start.Add(time.Duration(minutes) * time.Minute).Format(time.RFC3339), "timeZone": tz},
	}
	var g gEvent
	err := c.callJSON(ctx, http.MethodPatch, c.CalendarURL+"/calendars/primary/events/"+url.PathEscape(id)+"?sendUpdates="+sendUpdates(quiet), body, &g)
	return g.event(), err
}

// ---- Drive ----

// File is a file in the Studio folder on Drive.
type File struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	MimeType string   `json:"mimeType"`
	Size     string   `json:"size,omitempty"`
	Modified string   `json:"modifiedTime"`
	Link     string   `json:"webViewLink"`
	Icon     string   `json:"iconLink"`
	Thumb    string   `json:"thumbnailLink,omitempty"`
	Parents  []string `json:"parents,omitempty"`
}

const fileFields = "id,name,mimeType,size,modifiedTime,webViewLink,iconLink,thumbnailLink,parents"

// FolderMime is Drive's type for folders.
const FolderMime = "application/vnd.google-apps.folder"

// FolderLink is the Drive address of a folder.
func FolderLink(id string) string { return "https://drive.google.com/drive/folders/" + id }

// FolderName is the Drive folder Studio keeps its files in.
const FolderName = "Aftermorphe Studio"

func (c *Client) folderID(ctx context.Context) (string, error) {
	c.init()
	c.mu.Lock()
	id := c.folder
	c.mu.Unlock()
	if id != "" {
		return id, nil
	}
	q := url.Values{"q": {"name = '" + FolderName + "' and mimeType = 'application/vnd.google-apps.folder' and trashed = false"}, "fields": {"files(id)"}, "spaces": {"drive"}}
	var r struct{ Files []struct{ ID string } }
	if err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files?"+q.Encode(), nil, &r); err != nil {
		return "", err
	}
	if len(r.Files) > 0 {
		id = r.Files[0].ID
	} else {
		var f File
		if err := c.callJSON(ctx, http.MethodPost, c.DriveURL+"/files?fields=id", map[string]any{"name": FolderName, "mimeType": "application/vnd.google-apps.folder"}, &f); err != nil {
			return "", err
		}
		id = f.ID
	}
	c.mu.Lock()
	c.folder = id
	c.mu.Unlock()
	return id, nil
}

// Files lists the Studio folder, newest first.
func (c *Client) Files(ctx context.Context) ([]File, error) {
	folder, err := c.folderID(ctx)
	if err != nil {
		return nil, err
	}
	q := url.Values{"q": {"'" + folder + "' in parents and trashed = false"}, "fields": {"files(" + fileFields + ")"}, "orderBy": {"modifiedTime desc"}, "pageSize": {"200"}}
	var r struct{ Files []File }
	if err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files?"+q.Encode(), nil, &r); err != nil {
		return nil, err
	}
	if r.Files == nil {
		r.Files = []File{}
	}
	return r.Files, nil
}

// Upload stores a file in the Studio folder.
func (c *Client) Upload(ctx context.Context, name, mimeType string, data io.Reader) (File, error) {
	folder, err := c.folderID(ctx)
	if err != nil {
		return File{}, err
	}
	return c.UploadTo(ctx, folder, name, mimeType, data)
}

// UploadTo stores a file in a folder Studio created.
func (c *Client) UploadTo(ctx context.Context, folder, name, mimeType string, data io.Reader) (File, error) {
	c.init()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	meta, _ := json.Marshal(map[string]any{"name": name, "parents": []string{folder}})
	h := textproto.MIMEHeader{"Content-Type": {"application/json; charset=UTF-8"}}
	p, _ := w.CreatePart(h)
	_, _ = p.Write(meta)
	if mimeType == "" {
		mimeType = "application/octet-stream"
	}
	p, _ = w.CreatePart(textproto.MIMEHeader{"Content-Type": {mimeType}})
	if _, err := io.Copy(p, data); err != nil {
		return File{}, err
	}
	_ = w.Close()
	var f File
	err := c.call(ctx, http.MethodPost, c.UploadURL+"/files?uploadType=multipart&fields="+fileFields, &buf, "multipart/related; boundary="+w.Boundary(), &f)
	return f, err
}

// ---- Folders ----

// RootFolder returns the id of the "Aftermorphe Studio" folder, creating it if needed.
func (c *Client) RootFolder(ctx context.Context) (string, error) { return c.folderID(ctx) }

// qstr quotes a value for a Drive search query.
func qstr(s string) string {
	return "'" + strings.NewReplacer(`\`, `\\`, `'`, `\'`).Replace(s) + "'"
}

// FindFolder returns the id of the folder called name inside parent, or "" if there isn't one.
func (c *Client) FindFolder(ctx context.Context, parent, name string) (string, error) {
	c.init()
	key := parent + "/" + name
	c.mu.Lock()
	id := c.folders[key]
	c.mu.Unlock()
	if id != "" {
		return id, nil
	}
	q := url.Values{"q": {"name = " + qstr(name) + " and " + qstr(parent) + " in parents and mimeType = '" + FolderMime + "' and trashed = false"},
		"fields": {"files(id)"}, "spaces": {"drive"}, "orderBy": {"createdTime"}}
	var r struct{ Files []struct{ ID string } }
	if err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files?"+q.Encode(), nil, &r); err != nil {
		return "", err
	}
	if len(r.Files) == 0 {
		return "", nil
	}
	c.remember(key, r.Files[0].ID)
	return r.Files[0].ID, nil
}

func (c *Client) remember(key, id string) {
	c.mu.Lock()
	if c.folders == nil {
		c.folders = map[string]string{}
	}
	if id == "" {
		delete(c.folders, key)
	} else {
		c.folders[key] = id
	}
	c.mu.Unlock()
}

// EnsureFolder returns the folder called name inside parent, creating it if needed.
func (c *Client) EnsureFolder(ctx context.Context, parent, name string) (string, error) {
	id, err := c.FindFolder(ctx, parent, name)
	if err != nil || id != "" {
		return id, err
	}
	var f File
	if err := c.callJSON(ctx, http.MethodPost, c.DriveURL+"/files?fields=id", map[string]any{"name": name, "mimeType": FolderMime, "parents": []string{parent}}, &f); err != nil {
		return "", err
	}
	c.remember(parent+"/"+name, f.ID)
	return f.ID, nil
}

// MoveFolder moves a folder (with everything in it) from one parent to another.
func (c *Client) MoveFolder(ctx context.Context, id, from, to, name string) error {
	c.init()
	q := url.Values{"addParents": {to}, "removeParents": {from}, "fields": {"id"}}
	if err := c.callJSON(ctx, http.MethodPatch, c.DriveURL+"/files/"+url.PathEscape(id)+"?"+q.Encode(), map[string]any{}, nil); err != nil {
		return err
	}
	c.remember(from+"/"+name, "")
	c.remember(to+"/"+name, id)
	return nil
}

// FilesIn lists the files (not folders) directly inside any of the folders, newest first.
func (c *Client) FilesIn(ctx context.Context, folders []string) ([]File, error) {
	c.init()
	out := []File{}
	for len(folders) > 0 {
		n := min(len(folders), 20)
		var ors []string
		for _, f := range folders[:n] {
			ors = append(ors, qstr(f)+" in parents")
		}
		folders = folders[n:]
		page := ""
		for {
			q := url.Values{"q": {"(" + strings.Join(ors, " or ") + ") and mimeType != '" + FolderMime + "' and trashed = false"},
				"fields": {"nextPageToken,files(" + fileFields + ")"}, "orderBy": {"modifiedTime desc"}, "pageSize": {"500"}}
			if page != "" {
				q.Set("pageToken", page)
			}
			var r struct {
				Files []File
				Next  string `json:"nextPageToken"`
			}
			if err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files?"+q.Encode(), nil, &r); err != nil {
				return nil, err
			}
			out = append(out, r.Files...)
			if r.Next == "" || len(out) >= 2000 {
				break
			}
			page = r.Next
		}
	}
	return out, nil
}

// MaxDownload is the largest Drive file Download reads.
const MaxDownload = 20 << 20

// Download reads a file's bytes and its type. With the drive.file scope this
// works only for files Studio created or uploaded (the Studio folder).
func (c *Client) Download(ctx context.Context, id string) ([]byte, string, error) {
	c.init()
	id = strings.TrimSpace(id)
	if id == "" {
		return nil, "", errors.New("no Drive file id")
	}
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DriveURL+"/files/"+url.PathEscape(id)+"?alt=media", nil)
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	res, err := c.HTTP.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("google: %w", err)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, MaxDownload+1))
	if err != nil {
		return nil, "", fmt.Errorf("google: %w", err)
	}
	if res.StatusCode/100 != 2 {
		if res.StatusCode == 404 {
			return nil, "", &APIError{Status: 404, Message: "that file isn't in the Aftermorphe Studio folder (Studio can only open files it uploaded)"}
		}
		return nil, "", &APIError{Status: res.StatusCode, Message: res.Status}
	}
	if len(b) > MaxDownload {
		return nil, "", errors.New("that file is larger than 20 MB")
	}
	return b, res.Header.Get("Content-Type"), nil
}

// GetFile reads a file's details (name, type, size).
func (c *Client) GetFile(ctx context.Context, id string) (File, error) {
	c.init()
	var f File
	err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files/"+url.PathEscape(strings.TrimSpace(id))+"?fields="+fileFields, nil, &f)
	return f, err
}

// Open streams a file's bytes (for large files such as videos). The caller closes the body.
func (c *Client) Open(ctx context.Context, id string) (io.ReadCloser, string, int64, error) {
	c.init()
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return nil, "", 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DriveURL+"/files/"+url.PathEscape(strings.TrimSpace(id))+"?alt=media", nil)
	if err != nil {
		return nil, "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	// No overall timeout: a long video may take minutes to stream; ctx bounds it.
	res, err := (&http.Client{Transport: c.HTTP.Transport}).Do(req)
	if err != nil {
		return nil, "", 0, fmt.Errorf("google: %w", err)
	}
	if res.StatusCode/100 != 2 {
		_ = res.Body.Close()
		return nil, "", 0, &APIError{Status: res.StatusCode, Message: res.Status}
	}
	return res.Body, res.Header.Get("Content-Type"), res.ContentLength, nil
}

// Stream starts reading a file for a browser, passing on a Range header so
// video players can seek. The caller copies the headers and body and closes it.
func (c *Client) Stream(ctx context.Context, id, rng string) (*http.Response, error) {
	c.init()
	tok, _, err := c.accessToken(ctx)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.DriveURL+"/files/"+url.PathEscape(strings.TrimSpace(id))+"?alt=media", nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if rng != "" {
		req.Header.Set("Range", rng)
	}
	res, err := (&http.Client{Transport: c.HTTP.Transport}).Do(req)
	if err != nil {
		return nil, fmt.Errorf("google: %w", err)
	}
	if res.StatusCode/100 != 2 && res.StatusCode != http.StatusRequestedRangeNotSatisfiable {
		_ = res.Body.Close()
		return nil, &APIError{Status: res.StatusCode, Message: res.Status}
	}
	return res, nil
}

// Trash moves a Studio file to Drive's bin (restorable for 30 days).
func (c *Client) Trash(ctx context.Context, id string) error {
	c.init()
	return c.callJSON(ctx, http.MethodPatch, c.DriveURL+"/files/"+url.PathEscape(id), map[string]bool{"trashed": true}, nil)
}

// ---- Sheets ----

// ExportSheet creates a Google Sheet in the Studio folder holding rows.
func (c *Client) ExportSheet(ctx context.Context, title string, rows [][]any) (File, error) {
	c.init()
	if len(rows) == 0 {
		return File{}, errors.New("nothing to export")
	}
	folder, err := c.folderID(ctx)
	if err != nil {
		return File{}, err
	}
	var f File
	meta := map[string]any{"name": title, "mimeType": "application/vnd.google-apps.spreadsheet", "parents": []string{folder}}
	if err := c.callJSON(ctx, http.MethodPost, c.DriveURL+"/files?fields="+fileFields, meta, &f); err != nil {
		return File{}, err
	}
	err = c.callJSON(ctx, http.MethodPut, c.SheetsURL+"/spreadsheets/"+url.PathEscape(f.ID)+"/values/A1?valueInputOption=USER_ENTERED", map[string]any{"values": rows}, nil)
	return f, err
}

// Children lists what's directly inside a folder: folders first (by name),
// then files, newest first.
func (c *Client) Children(ctx context.Context, folder string) ([]File, error) {
	c.init()
	var out []File
	page := ""
	for {
		q := url.Values{"q": {qstr(folder) + " in parents and trashed = false"}, "fields": {"nextPageToken,files(" + fileFields + ")"},
			"orderBy": {"folder,name_natural"}, "pageSize": {"500"}}
		if page != "" {
			q.Set("pageToken", page)
		}
		var r struct {
			Files []File
			Next  string `json:"nextPageToken"`
		}
		if err := c.callJSON(ctx, http.MethodGet, c.DriveURL+"/files?"+q.Encode(), nil, &r); err != nil {
			return nil, err
		}
		out = append(out, r.Files...)
		if r.Next == "" || len(out) >= 2000 {
			break
		}
		page = r.Next
	}
	var dirs, files []File
	for _, f := range out {
		if f.MimeType == FolderMime {
			dirs = append(dirs, f)
		} else {
			files = append(files, f)
		}
	}
	sort.SliceStable(files, func(i, j int) bool { return files[i].Modified > files[j].Modified })
	return append(append([]File{}, dirs...), files...), nil
}

// Move puts a file or folder in another folder.
func (c *Client) Move(ctx context.Context, id, from, to string) error {
	c.init()
	q := url.Values{"addParents": {to}, "removeParents": {from}, "fields": {"id"}}
	return c.callJSON(ctx, http.MethodPatch, c.DriveURL+"/files/"+url.PathEscape(id)+"?"+q.Encode(), map[string]any{}, nil)
}

// Rename gives a file or folder a new name.
func (c *Client) Rename(ctx context.Context, id, name string) (File, error) {
	c.init()
	var f File
	err := c.callJSON(ctx, http.MethodPatch, c.DriveURL+"/files/"+url.PathEscape(id)+"?fields="+fileFields, map[string]any{"name": name}, &f)
	return f, err
}

// ExportSheetTo makes a Google Sheet with rows in a folder Studio created.
func (c *Client) ExportSheetTo(ctx context.Context, folder, title string, rows [][]any) (File, error) {
	c.init()
	if len(rows) == 0 {
		return File{}, errors.New("nothing to export")
	}
	var f File
	meta := map[string]any{"name": title, "mimeType": "application/vnd.google-apps.spreadsheet", "parents": []string{folder}}
	if err := c.callJSON(ctx, http.MethodPost, c.DriveURL+"/files?fields="+fileFields, meta, &f); err != nil {
		return File{}, err
	}
	err := c.callJSON(ctx, http.MethodPut, c.SheetsURL+"/spreadsheets/"+url.PathEscape(f.ID)+"/values/A1?valueInputOption=USER_ENTERED", map[string]any{"values": rows}, nil)
	return f, err
}
