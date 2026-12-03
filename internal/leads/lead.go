// Package leads holds the CRM lead model, its validation and scoring, the
// mapping to and from Notion, and an in-memory cache that keeps Studio fast.
package leads

import (
	"errors"
	"net/mail"
	"regexp"
	"slices"
	"strings"
	"time"
)

// Stages of the sales pipeline, in order.
var Stages = []string{"New", "Contacted", "Discovery", "Proposal", "Negotiation", "Won", "Lost"}

// StageProbability is the chance a lead in each stage closes, used for the
// weighted forecast.
var StageProbability = map[string]float64{
	"New": .1, "Contacted": .2, "Discovery": .4, "Proposal": .6, "Negotiation": .8, "Won": 1, "Lost": 0,
}

// Option lists shared with the Notion schema and the Studio UI.
var (
	Sources     = []string{"Instagram comment", "Instagram DM", "Website form", "Meta lead ad", "Google ads form", "Referral", "WhatsApp", "LinkedIn", "Cold outreach", "Event", "Other"}
	Services    = []string{"AI Ads", "SEO", "Website", "Content", "UGC ads", "À la carte", "Full growth system"}
	Interests   = []string{"AI Ads", "SEO", "Website", "Content", "UGC ads", "Branding", "Automation", "À la carte"}
	Industries  = []string{"E-commerce / D2C", "Restaurant / café", "Real estate", "Clinic / healthcare", "Education / coaching", "Salon / beauty", "Fitness", "Retail store", "B2B / SaaS", "Travel / hospitality", "Manufacturing", "Creator / personal brand", "Other"}
	TeamSizes   = []string{"Solo", "2–10", "11–50", "51–200", "200+"}
	Timelines   = []string{"ASAP", "This month", "1–3 months", "3+ months", "Just exploring"}
	Decisions   = []string{"Decision maker", "Influencer", "Unknown"}
	Temps       = []string{"Hot", "Warm", "Cold"}
	Currencies  = []string{"INR", "USD"}
	LostReasons = []string{"Price / budget", "Went with a competitor", "No response", "Not a good fit", "Timing — revisit later", "Doing it in-house", "Other"}
	ActTypes    = []string{"Note", "Call", "WhatsApp", "Email", "Meeting", "DM", "Stage", "Created"}
)

// Lead is one row of the Notion Leads database.
type Lead struct {
	ID          string   `json:"id"`
	URL         string   `json:"url,omitempty"`
	Name        string   `json:"name"`
	Role        string   `json:"role"`
	Email       string   `json:"email"`
	Phone       string   `json:"phone"`
	Instagram   string   `json:"instagram"`
	LinkedIn    string   `json:"linkedin"`
	Company     string   `json:"company"`
	Website     string   `json:"website"`
	Industry    string   `json:"industry"`
	Size        string   `json:"size"`
	City        string   `json:"city"`
	Country     string   `json:"country"`
	Service     string   `json:"service"`
	Interests   []string `json:"interests"`
	Budget      *float64 `json:"budget"`
	Currency    string   `json:"cur"`
	AdSpend     *float64 `json:"spend"`
	Timeline    string   `json:"timeline"`
	Decision    string   `json:"decision"`
	Source      string   `json:"source"`
	Campaign    string   `json:"campaign"`
	Referrer    string   `json:"referrer"`
	Stage       string   `json:"status"`
	Temp        string   `json:"temp"`
	Consent     bool     `json:"consent"`
	Goals       string   `json:"goals"`
	Pains       string   `json:"pains"`
	Competitors string   `json:"competitors"`
	Next        string   `json:"next"`
	NextAction  string   `json:"nextAction"`
	Tags        []string `json:"tags"`
	Notes       string   `json:"notes"`
	LostReason  string   `json:"lostReason"`
	LostFrom    string   `json:"lostFrom"`
	ActCount    int      `json:"actCount"`

	StageChanged time.Time `json:"stageAt"`
	WonAt        time.Time `json:"wonAt"`
	CreatedAt    time.Time `json:"createdAt"`
	EditedAt     time.Time `json:"editedAt"`

	// Computed on read, never stored as input.
	Score Score  `json:"score"`
	Heat  string `json:"heat"`
}

var (
	reDate  = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	reNonPh = regexp.MustCompile(`[^\d+]`)
	rePass  = regexp.MustCompile(`(?i)(pass(word|code)?|pwd|otp|pin)\s*[:=]`)
)

// ErrInvalid wraps every validation failure so handlers can answer 400.
var ErrInvalid = errors.New("invalid lead")

type invalidErr struct{ msg string }

func (e invalidErr) Error() string { return e.msg }
func (e invalidErr) Unwrap() error { return ErrInvalid }

func invalid(msg string) error { return invalidErr{msg} }

// Normalize trims and bounds every field, drops unknown option values and
// validates the lead. It is applied to everything written to Notion.
func (l *Lead) Normalize() error {
	t := func(s string, n int) string {
		s = strings.TrimSpace(s)
		if r := []rune(s); len(r) > n {
			s = string(r[:n])
		}
		return s
	}
	for _, p := range []*string{&l.Name, &l.Role, &l.Instagram, &l.Company, &l.City, &l.Country, &l.Campaign, &l.Referrer, &l.Competitors, &l.NextAction} {
		*p = t(*p, 300)
	}
	for _, p := range []*string{&l.Goals, &l.Pains, &l.Notes} {
		*p = t(*p, 8000)
	}
	l.Email = strings.ToLower(t(l.Email, 254))
	l.Phone = t(reNonPh.ReplaceAllString(l.Phone, ""), 20)
	l.Website, l.LinkedIn = cleanURL(l.Website), cleanURL(l.LinkedIn)
	oneOf := func(v string, opts []string) string {
		if slices.Contains(opts, v) {
			return v
		}
		return ""
	}
	l.Industry = oneOf(l.Industry, Industries)
	l.Size = oneOf(l.Size, TeamSizes)
	l.Service = oneOf(l.Service, Services)
	l.Timeline = oneOf(l.Timeline, Timelines)
	l.Decision = oneOf(l.Decision, Decisions)
	l.Source = oneOf(l.Source, Sources)
	l.Temp = oneOf(l.Temp, Temps)
	l.LostReason = oneOf(l.LostReason, LostReasons)
	l.LostFrom = oneOf(l.LostFrom, Stages)
	if l.Currency != "USD" {
		l.Currency = "INR"
	}
	if !slices.Contains(Stages, l.Stage) {
		l.Stage = "New"
	}
	var ints []string
	for _, i := range l.Interests {
		if slices.Contains(Interests, i) && !slices.Contains(ints, i) {
			ints = append(ints, i)
		}
	}
	l.Interests = ints
	var tags []string
	for _, g := range l.Tags {
		g = t(strings.TrimPrefix(strings.TrimSpace(g), "#"), 40)
		if g != "" && !slices.Contains(tags, g) && len(tags) < 12 {
			tags = append(tags, g)
		}
	}
	l.Tags = tags
	for _, p := range []**float64{&l.Budget, &l.AdSpend} {
		if *p != nil && (**p < 0 || **p > 1e10) {
			*p = nil
		}
	}
	if l.Next != "" && !reDate.MatchString(l.Next) {
		l.Next = ""
	}

	if l.Name == "" {
		return invalid("name is required")
	}
	if l.Email != "" {
		if a, err := mail.ParseAddress(l.Email); err != nil || a.Address != l.Email {
			return invalid("email address doesn't look right")
		}
	}
	for _, s := range []string{l.Notes, l.Goals, l.Pains, l.NextAction, l.Competitors} {
		if rePass.MatchString(s) {
			return invalid("this looks like a password — don't store passwords in the CRM")
		}
	}
	return nil
}

func cleanURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.HasPrefix(s, "http://") && !strings.HasPrefix(s, "https://") {
		s = "https://" + s
	}
	if len(s) > 500 || strings.ContainsAny(s, " \"<>") {
		return ""
	}
	return s
}

// Activity is one entry on a lead's timeline (Notion Activities database).
type Activity struct {
	ID     string    `json:"id"`
	LeadID string    `json:"lead"`
	Type   string    `json:"type"`
	Text   string    `json:"text"`
	At     time.Time `json:"at"`
}

// Normalize validates an activity.
func (a *Activity) Normalize() error {
	a.Text = strings.TrimSpace(a.Text)
	if r := []rune(a.Text); len(r) > 4000 {
		a.Text = string(r[:4000])
	}
	if !slices.Contains(ActTypes, a.Type) {
		a.Type = "Note"
	}
	if a.LeadID == "" || a.Text == "" {
		return invalid("activity needs a lead and some text")
	}
	if rePass.MatchString(a.Text) {
		return invalid("this looks like a password — don't store passwords in the CRM")
	}
	if a.At.IsZero() {
		a.At = time.Now()
	}
	return nil
}
