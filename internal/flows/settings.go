package flows

import (
	"strings"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/leadgen"
)

// Settings are the admin's choices that workflows share: who's writing,
// who the ideal customer is, how outreach emails go out and which emails
// count as good. Only the signed-in admin can change them (Studio has one
// login, and Claude's connector can't edit workflows or their settings).
type Settings struct {
	// AI
	AIProvider string `json:"aiProvider"` // openai, gemini, anthropic, openrouter, custom
	AIModel    string `json:"aiModel"`
	Business   string `json:"business"` // about your business, the AI's system prompt
	ICP        string `json:"icp"`      // ideal customer, for scoring
	Hot        int    `json:"hot"`      // score at or above: HOT
	Warm       int    `json:"warm"`     // score at or above: WARM

	// Outreach email
	SenderName  string `json:"senderName"`
	ReplyTo     string `json:"replyTo"`
	Signature   string `json:"signature"`
	Unsubscribe string `json:"unsubscribe"` // the line added under each email; {{link}} is the link
	DailyCap    int    `json:"dailyCap"`    // most outreach emails sent a day
	GapSecs     int    `json:"gapSecs"`     // seconds between sends
	SendFrom    string `json:"sendFrom"`    // earliest send time, "09:30"
	SendTo      string `json:"sendTo"`      // latest send time, "18:30"
	Postal      string `json:"postal"`      // optional postal address under India emails

	// US outreach ("Email them (US)"): US law (CAN-SPAM) needs a real
	// postal address in every email; sends follow US business hours.
	USSenderName string `json:"usSenderName"`
	USReplyTo    string `json:"usReplyTo"`
	USSignature  string `json:"usSignature"`
	USPostal     string `json:"usPostal"`
	USZone       string `json:"usZone"` // IANA zone, e.g. America/New_York
	USSendFrom   string `json:"usSendFrom"`
	USSendTo     string `json:"usSendTo"`
	USDailyCap   int    `json:"usDailyCap"`
	USWeekdays   bool   `json:"usWeekdays"` // only Monday to Friday, US time

	// Email checks
	RoleOK        bool   `json:"roleOk"`  // info@, sales@ … count as valid
	FreeOK        bool   `json:"freeOk"`  // gmail.com … count as valid
	SiteDomain    bool   `json:"siteDom"` // the email must be on the website's domain
	MinScore      int    `json:"minScore"`
	RolePrefixes  string `json:"rolePrefixes"`  // extra, comma or line separated
	FreeProviders string `json:"freeProviders"` // extra
	Blocked       string `json:"blocked"`       // domains or addresses never to email
	Disposable    string `json:"disposable"`    // extra throwaway domains
	Junk          string `json:"junk"`          // extra text that marks an address as junk

	// Limits per run
	MaxAI    int `json:"maxAi"`
	MaxLeads int `json:"maxLeads"`
	MaxCrawl int `json:"maxCrawl"`

	Country string `json:"country"` // default for phone numbers

}

// DefaultSettings are used until the admin saves their own.
func DefaultSettings() Settings {
	return Settings{
		Business:     "You write for Aftermorphe, a growth agency in Kolkata, India (AI ads, SEO, websites, content and UGC ads). Plain, warm, specific; no hype, no emojis, no hashtags.",
		ICP:          "Indian small and mid-sized businesses with real customers and reviews (4+ stars, 30+ reviews) but a weak or missing website, few online bookings, or little social media presence. They can afford ₹15,000–₹60,000 a month for marketing.",
		Hot:          75,
		Warm:         50,
		SenderName:   "Sagnik from Aftermorphe",
		Signature:    "Sagnik\nAftermorphe · aftermorphe.com",
		Unsubscribe:  "Not interested? Reply “no” or unsubscribe here: {{link}}",
		DailyCap:     30,
		GapSecs:      45,
		SendFrom:     "09:30",
		SendTo:       "18:30",
		USSenderName: "Sagnik from Aftermorphe",
		USSignature:  "Sagnik\nAftermorphe · aftermorphe.com",
		USZone:       "America/New_York",
		USSendFrom:   "09:00",
		USSendTo:     "16:30",
		USDailyCap:   30,
		USWeekdays:   true,
		RoleOK:       true,
		FreeOK:       true,
		MinScore:     50,
		MaxAI:        60,
		MaxLeads:     60,
		MaxCrawl:     60,
		Country:      "IN",
	}
}

// Fix fills blanks with defaults and keeps numbers in range.
func (s Settings) Fix() Settings {
	d := DefaultSettings()
	if strings.TrimSpace(s.Business) == "" {
		s.Business = d.Business
	}
	if strings.TrimSpace(s.ICP) == "" {
		s.ICP = d.ICP
	}
	clamp := func(v *int, def, lo, hi int) {
		if *v == 0 {
			*v = def
		}
		if *v < lo {
			*v = lo
		}
		if *v > hi {
			*v = hi
		}
	}
	clamp(&s.Hot, d.Hot, 1, 100)
	clamp(&s.Warm, d.Warm, 1, 100)
	if s.Warm > s.Hot {
		s.Warm = s.Hot
	}
	clamp(&s.DailyCap, d.DailyCap, 1, 400) // Gmail's own limit is about 500 a day
	clamp(&s.GapSecs, d.GapSecs, 5, 600)
	clamp(&s.MinScore, d.MinScore, 1, 100)
	clamp(&s.MaxAI, d.MaxAI, 1, MaxAI)
	clamp(&s.MaxLeads, d.MaxLeads, 1, MaxLeads)
	clamp(&s.MaxCrawl, d.MaxCrawl, 1, MaxCrawl)
	if clock(s.SendFrom, -1) < 0 {
		s.SendFrom = d.SendFrom
	}
	if clock(s.SendTo, -1) < 0 {
		s.SendTo = d.SendTo
	}
	clamp(&s.USDailyCap, d.USDailyCap, 1, 400)
	if _, err := time.LoadLocation(s.USZone); err != nil || !strings.HasPrefix(s.USZone, "America/") {
		s.USZone = d.USZone
	}
	if clock(s.USSendFrom, -1) < 0 {
		s.USSendFrom = d.USSendFrom
	}
	if clock(s.USSendTo, -1) < 0 {
		s.USSendTo = d.USSendTo
	}
	if strings.TrimSpace(s.USSenderName) == "" {
		s.USSenderName = s.SenderName
	}
	if s.Country == "" {
		s.Country = d.Country
	}
	if strings.TrimSpace(s.Unsubscribe) == "" || !strings.Contains(s.Unsubscribe, "{{link}}") {
		s.Unsubscribe = strings.TrimSpace(s.Unsubscribe + " " + "{{link}}") // the link always goes out
	}
	return s
}

// Tier turns a score into HOT, WARM or COLD.
func (s Settings) Tier(score float64) string {
	switch {
	case score >= float64(s.Hot):
		return "HOT"
	case score >= float64(s.Warm):
		return "WARM"
	}
	return "COLD"
}

// Region is how one outreach region sends: India (the default) or US.
type Region struct {
	Name, Sender, ReplyTo, Signature, Postal string
	Loc                                      *time.Location
	From, To                                 string
	Cap                                      int
	Weekdays                                 bool
}

// RegionOf gives the sending rules for "US" or anything else (India).
func (s Settings) RegionOf(name string) Region {
	if name == "US" {
		loc, err := time.LoadLocation(s.USZone)
		if err != nil {
			loc = time.FixedZone("ET", -5*3600)
		}
		return Region{Name: "US", Sender: s.USSenderName, ReplyTo: firstSet(s.USReplyTo, s.ReplyTo), Signature: s.USSignature, Postal: s.USPostal,
			Loc: loc, From: s.USSendFrom, To: s.USSendTo, Cap: s.USDailyCap, Weekdays: s.USWeekdays}
	}
	return Region{Name: "India", Sender: s.SenderName, ReplyTo: s.ReplyTo, Signature: s.Signature, Postal: s.Postal, Loc: ist, From: s.SendFrom, To: s.SendTo, Cap: s.DailyCap}
}

func firstSet(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

// Open reports whether emails may go out at t in this region.
func (r Region) Open(t time.Time) bool {
	t = t.In(r.Loc)
	if r.Weekdays && (t.Weekday() == time.Saturday || t.Weekday() == time.Sunday) {
		return false
	}
	m, a, b := t.Hour()*60+t.Minute(), clock(r.From, 0), clock(r.To, 24*60-1)
	if a <= b {
		return m >= a && m <= b
	}
	return m >= a || m <= b
}

// SendWindow reports whether a time of day (minutes) is inside the hours
// outreach emails may go out.
func (s Settings) SendWindow(minute int) bool {
	a, b := clock(s.SendFrom, 0), clock(s.SendTo, 24*60-1)
	if a <= b {
		return minute >= a && minute <= b
	}
	return minute >= a || minute <= b
}

func words(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool { return r == ',' || r == '\n' || r == ';' || r == ' ' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, strings.TrimPrefix(p, "@"))
		}
	}
	return out
}

// Rules gives the email checker's rules: the built-in lists plus the
// admin's additions.
func (s Settings) Rules() leadgen.Rules {
	r := leadgen.Defaults
	cp := func(a []string) []string { return append([]string(nil), a...) }
	r.RolePrefixes, r.FreeProviders, r.Blocked, r.Disposable, r.JunkPatterns = cp(r.RolePrefixes), cp(r.FreeProviders), cp(r.Blocked), cp(r.Disposable), cp(r.JunkPatterns)
	r.RoleOK, r.FreeOK, r.RequireSiteDom, r.MinScore = s.RoleOK, s.FreeOK, s.SiteDomain, s.MinScore
	r.RolePrefixes = append(r.RolePrefixes, words(s.RolePrefixes)...)
	r.FreeProviders = append(r.FreeProviders, words(s.FreeProviders)...)
	r.Blocked = append(r.Blocked, words(s.Blocked)...)
	r.Disposable = append(r.Disposable, words(s.Disposable)...)
	r.JunkPatterns = append(r.JunkPatterns, words(s.Junk)...)
	return r
}
