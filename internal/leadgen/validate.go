package leadgen

import (
	"context"
	"errors"
	"net"
	"net/mail"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// Resolver is the DNS lookups validation needs (net.Resolver fits).
type Resolver interface {
	LookupMX(ctx context.Context, name string) ([]*net.MX, error)
	LookupHost(ctx context.Context, host string) ([]string, error)
}

// Rules are the admin's settings for what counts as a good address.
type Rules struct {
	RolePrefixes   []string // info, sales, … → "review" unless RoleOK
	RoleOK         bool
	FreeProviders  []string // gmail.com, … ; flagged, and "review" unless FreeOK
	FreeOK         bool
	Disposable     []string // extra disposable domains
	Blocked        []string // domains or addresses never to use
	JunkPatterns   []string // extra patterns that mark junk addresses
	RequireSiteDom bool     // only addresses on the website's own domain count as valid
	MinScore       int      // below this a reachable address is "review" (0: 50)
}

// Defaults are sensible starting rules for Indian small businesses (where
// owners often use Gmail, so free addresses count as valid).
var Defaults = Rules{
	RolePrefixes:  []string{"admin", "billing", "careers", "hr", "jobs", "help", "info", "contact", "enquiry", "enquiries", "hello", "mail", "office", "sales", "support", "team", "marketing", "accounts", "webmaster", "postmaster", "abuse", "privacy", "legal", "press", "media"},
	RoleOK:        true,
	FreeProviders: []string{"gmail.com", "googlemail.com", "yahoo.com", "yahoo.co.in", "yahoo.in", "hotmail.com", "outlook.com", "live.com", "msn.com", "icloud.com", "me.com", "aol.com", "rediffmail.com", "zoho.com", "zohomail.in", "proton.me", "protonmail.com", "gmx.com", "yandex.com", "mail.com"},
	FreeOK:        true,
}

// disposable is a starter list of throwaway-mail domains; admins add more.
var disposable = strings.Fields(`10minutemail.com 10minutemail.net 20minutemail.com 33mail.com anonbox.net burnermail.io
byom.de discard.email dispostable.com dropmail.me emailondeck.com fakeinbox.com fakemail.net getairmail.com getnada.com
guerrillamail.com guerrillamail.net guerrillamail.org guerrillamailblock.com harakirimail.com inboxbear.com inboxkitten.com
jetable.org mail-temp.com mailcatch.com maildrop.cc mailinator.com mailinator.net mailnesia.com mailpoof.com mailsac.com
mintemail.com moakt.com mohmal.com mytemp.email mytrashmail.com nada.email no-spam.ws nowmymail.com sharklasers.com
spam4.me spambog.com spamgourmet.com spamex.com temp-mail.io temp-mail.org tempail.com tempinbox.com tempmail.dev
tempmail.net tempmailo.com tempr.email throwawaymail.com trash-mail.com trashmail.com trashmail.de trashmail.net
yopmail.com yopmail.fr yopmail.net emailfake.com tmpmail.org tmpmail.net mailtemp.net disposablemail.com spambox.us
grr.la pokemail.net 1secmail.com 1secmail.net 1secmail.org vjuum.com laafd.com txcct.com rteet.com dpptd.com kzccv.com
tmail.ws tempmailaddress.com emailtemporanea.net fakemailgenerator.com mailforspam.com spamfree24.org wegwerfmail.de`)

// Check is the result for one address.
type Check struct {
	Email       string   `json:"email"`
	Status      string   `json:"status"` // valid, review or invalid
	Reasons     []string `json:"reasons"`
	Domain      string   `json:"domain"`
	MX          bool     `json:"mx"`
	MailHost    string   `json:"mailHost"`
	Provider    string   `json:"provider"` // Google Workspace, Microsoft 365, Zoho, …
	Role        bool     `json:"role"`
	Free        bool     `json:"free"`
	Disposable  bool     `json:"disposable"`
	SiteDomain  bool     `json:"siteDomain"` // on the business website's domain
	Score       int      `json:"score"`      // 0–100
	DomainError string   `json:"domainError,omitempty"`
}

// Validator checks addresses, caching DNS answers per domain.
type Validator struct {
	DNS   Resolver
	Rules Rules
	mu    sync.Mutex
	cache map[string]dnsInfo
}

type dnsInfo struct {
	mx      []*net.MX
	hasA    bool
	nullMX  bool
	tempErr bool
	err     string
}

var reStrict = regexp.MustCompile(`^[a-z0-9](?:[a-z0-9._%+\-]{0,62}[a-z0-9])?@[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?)*\.[a-z]{2,24}$`)

func inList(v string, list []string) bool {
	for _, x := range list {
		if x = strings.ToLower(strings.TrimSpace(x)); x != "" && (v == x || strings.HasSuffix(v, "."+x)) {
			return true
		}
	}
	return false
}

func (v *Validator) lookup(ctx context.Context, domain string) dnsInfo {
	v.mu.Lock()
	if v.cache == nil {
		v.cache = map[string]dnsInfo{}
	}
	if d, ok := v.cache[domain]; ok {
		v.mu.Unlock()
		return d
	}
	v.mu.Unlock()
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	var d dnsInfo
	mx, err := v.DNS.LookupMX(ctx, domain)
	if err != nil {
		var de *net.DNSError
		if errors.As(err, &de) && (de.IsTemporary || de.IsTimeout) {
			d.tempErr = true
		}
		d.err = err.Error()
	}
	for _, m := range mx {
		if m.Host == "." || m.Host == "" {
			d.nullMX = true
		}
	}
	if !d.nullMX {
		d.mx = mx
	}
	if len(d.mx) == 0 && !d.nullMX {
		if hs, err := v.DNS.LookupHost(ctx, domain); err == nil && len(hs) > 0 {
			d.hasA = true // mail falls back to the A record (RFC 5321)
		}
	}
	v.mu.Lock()
	v.cache[domain] = d
	v.mu.Unlock()
	return d
}

func provider(host string) string {
	h := strings.ToLower(host)
	switch {
	case strings.Contains(h, "google.com") || strings.Contains(h, "googlemail"):
		return "Google"
	case strings.Contains(h, "outlook.com") || strings.Contains(h, "protection.outlook"):
		return "Microsoft 365"
	case strings.Contains(h, "zoho"):
		return "Zoho"
	case strings.Contains(h, "yahoo") || strings.Contains(h, "yahoodns"):
		return "Yahoo"
	case strings.Contains(h, "secureserver.net"):
		return "GoDaddy"
	case strings.Contains(h, "hostinger"):
		return "Hostinger"
	case strings.Contains(h, "rediff"):
		return "Rediffmail"
	case strings.Contains(h, "icloud") || strings.Contains(h, "me.com"):
		return "iCloud"
	case strings.Contains(h, "pphosted") || strings.Contains(h, "mimecast") || strings.Contains(h, "barracuda"):
		return "Security gateway"
	}
	return "Other"
}

// Validate checks one address. site is the business website (may be "").
func (v *Validator) Validate(ctx context.Context, email, site string) Check {
	e := strings.ToLower(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(email), "mailto:")))
	if i := strings.IndexAny(e, "?"); i >= 0 {
		e = e[:i]
	}
	c := Check{Email: e, Score: 100}
	bad := func(r string) Check { c.Status, c.Score = "invalid", 0; c.Reasons = append(c.Reasons, r); return c }
	if e == "" {
		return bad("no email")
	}
	if a, err := mail.ParseAddress(e); err != nil || a.Address != e || !reStrict.MatchString(e) || strings.Contains(e, "..") {
		return bad("not a valid email address")
	}
	c.Domain = Domain(e)
	local := e[:strings.Index(e, "@")]
	r := v.Rules
	if JunkEmail(e, r.JunkPatterns) {
		return bad("placeholder or junk address")
	}
	if inList(e, r.Blocked) || inList(c.Domain, r.Blocked) {
		return bad("on your blocked list")
	}
	if inList(c.Domain, disposable) || inList(c.Domain, r.Disposable) {
		c.Disposable = true
		return bad("disposable email service")
	}
	if site != "" {
		sd := Domain(site)
		c.SiteDomain = sd != "" && (c.Domain == sd || strings.HasSuffix(c.Domain, "."+sd) || strings.HasSuffix(sd, "."+c.Domain))
	}
	d := v.lookup(ctx, c.Domain)
	switch {
	case d.nullMX:
		c.DomainError = "domain refuses email (null MX)"
		return bad(c.DomainError)
	case len(d.mx) > 0:
		sort.Slice(d.mx, func(i, j int) bool { return d.mx[i].Pref < d.mx[j].Pref })
		c.MX, c.MailHost = true, strings.TrimSuffix(d.mx[0].Host, ".")
		c.Provider = provider(c.MailHost)
	case d.hasA:
		c.Reasons = append(c.Reasons, "no MX record; mail would go to the web server")
		c.Score -= 35
		c.Provider = "None (A record only)"
	case d.tempErr:
		c.Reasons = append(c.Reasons, "couldn't check the domain right now")
		c.Score -= 40
		c.DomainError = "DNS lookup failed for now"
	default:
		c.DomainError = "domain doesn't receive email"
		return bad(c.DomainError)
	}
	base := strings.Split(strings.Split(local, "+")[0], ".")[0]
	for _, p := range r.RolePrefixes {
		if p = strings.ToLower(strings.TrimSpace(p)); p != "" && (local == p || base == p) {
			c.Role = true
			break
		}
	}
	if c.Role {
		c.Score -= 15
		c.Reasons = append(c.Reasons, "shared inbox ("+local+"@)")
	}
	if inList(c.Domain, r.FreeProviders) {
		c.Free = true
		c.Score -= 10
		c.Reasons = append(c.Reasons, "free email provider")
	}
	if site != "" && !c.SiteDomain && !c.Free {
		c.Score -= 15
		c.Reasons = append(c.Reasons, "not on the website's domain")
	}
	c.Status = "valid"
	if (c.Role && !r.RoleOK) || (c.Free && !r.FreeOK) || (r.RequireSiteDom && !c.SiteDomain) || !c.MX || c.Score < minScore(r) {
		c.Status = "review"
	}
	c.Score = max(0, min(100, c.Score))
	if len(c.Reasons) == 0 {
		c.Reasons = []string{"looks deliverable"}
	}
	return c
}

// Best picks the most useful address from a list: valid before review,
// own-domain and personal before shared inboxes.
func (v *Validator) Best(ctx context.Context, emails []string, site string) (Check, []Check) {
	var all []Check
	for _, e := range emails {
		all = append(all, v.Validate(ctx, e, site))
	}
	rank := map[string]int{"valid": 0, "review": 1, "invalid": 2}
	sort.SliceStable(all, func(i, j int) bool {
		if rank[all[i].Status] != rank[all[j].Status] {
			return rank[all[i].Status] < rank[all[j].Status]
		}
		return all[i].Score > all[j].Score
	})
	if len(all) == 0 {
		return Check{Status: "invalid", Reasons: []string{"no email found"}}, nil
	}
	return all[0], all
}

func minScore(r Rules) int {
	if r.MinScore <= 0 {
		return 50
	}
	return r.MinScore
}
