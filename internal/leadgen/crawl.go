// Package leadgen finds and checks contact details for lead generation:
// it crawls a business's website for emails, phone numbers and social
// links, and validates email addresses (syntax, domain, MX records,
// disposable, role and free-provider addresses) without sending mail.
package leadgen

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

// Fetcher downloads public web pages. It refuses private, loopback and
// cloud-metadata addresses, so a workflow can't be pointed at Studio's
// own network.
type Fetcher struct {
	AllowPrivate bool // tests only
	UserAgent    string
	Timeout      time.Duration
	MaxBytes     int64
	once         sync.Once
	client       *http.Client
}

// ErrPrivate means the address resolves to a private network.
var ErrPrivate = errors.New("that address is on a private network")

func publicIP(ip net.IP) bool {
	return !(ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() ||
		ip.Equal(net.IPv4(169, 254, 169, 254)) || (ip.To4() != nil && ip.To4()[0] == 0) ||
		(ip.To4() != nil && ip.To4()[0] == 100 && ip.To4()[1]&0xC0 == 64)) // 100.64.0.0/10
}

func (f *Fetcher) httpc() *http.Client {
	f.once.Do(f.build) // workers share the fetcher
	return f.client
}

func (f *Fetcher) build() {
	d := &net.Dialer{Timeout: 8 * time.Second}
	if !f.AllowPrivate {
		d.Control = func(network, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return err
			}
			ip := net.ParseIP(host)
			if ip == nil || !publicIP(ip) {
				return ErrPrivate
			}
			return nil
		}
	}
	tr := &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: d.DialContext, TLSHandshakeTimeout: 8 * time.Second,
		ResponseHeaderTimeout: 12 * time.Second, MaxIdleConnsPerHost: 2}
	if !f.AllowPrivate {
		tr.Proxy = nil // the dial check must see the real destination
	}
	t := f.Timeout
	if t == 0 {
		t = 20 * time.Second
	}
	f.client = &http.Client{Timeout: t, Transport: tr, CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= 5 {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
			return errors.New("only web addresses can be followed")
		}
		return nil
	}}
}

// Page is one fetched page.
type Page struct {
	URL    string
	Status int
	HTML   string
}

// Get fetches a page (HTML only, size-capped).
func (f *Fetcher) Get(ctx context.Context, raw string) (Page, error) {
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return Page{}, errors.New("not a web address")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Page{}, err
	}
	ua := f.UserAgent
	if ua == "" {
		ua = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "en-IN,en;q=0.9")
	res, err := f.httpc().Do(req)
	if err != nil {
		return Page{}, err
	}
	defer res.Body.Close()
	max := f.MaxBytes
	if max == 0 {
		max = 2 << 20
	}
	p := Page{URL: res.Request.URL.String(), Status: res.StatusCode}
	if ct := res.Header.Get("Content-Type"); ct != "" && !strings.Contains(ct, "html") && !strings.Contains(ct, "text/plain") {
		return p, nil
	}
	b, _ := io.ReadAll(io.LimitReader(res.Body, max))
	p.HTML = string(b)
	return p, nil
}

// Site is what a crawl found.
type Site struct {
	URL         string   `json:"url"`    // final address of the home page
	Domain      string   `json:"domain"` // registrable-ish host, without www.
	OK          bool     `json:"ok"`     // home page answered 2xx
	Status      int      `json:"status"`
	HTTPS       bool     `json:"https"`
	Title       string   `json:"title"`
	Description string   `json:"description"`
	Emails      []string `json:"emails"`
	Phones      []string `json:"phones"`
	Instagram   string   `json:"instagram"`
	Facebook    string   `json:"facebook"`
	LinkedIn    string   `json:"linkedin"`
	WhatsApp    string   `json:"whatsapp"`
	YouTube     string   `json:"youtube"`
	X           string   `json:"x"`
	Text        string   `json:"text"` // visible text, for AI blocks
	Pages       []string `json:"pages"`
	Error       string   `json:"error,omitempty"`
}

// NormURL turns "example.com" or "www.example.com/x?y" into a full address.
func NormURL(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if !strings.Contains(s, "://") {
		s = "https://" + strings.TrimPrefix(s, "//")
	}
	u, err := url.Parse(s)
	if err != nil || u.Host == "" {
		return ""
	}
	u.Fragment = ""
	return u.String()
}

// Domain is a URL's or email's host without "www.".
func Domain(s string) string {
	s = strings.TrimSpace(strings.ToLower(s))
	if i := strings.LastIndex(s, "@"); i >= 0 && !strings.Contains(s, "/") {
		return s[i+1:]
	}
	u, err := url.Parse(NormURL(s))
	if err != nil {
		return ""
	}
	return strings.TrimPrefix(u.Hostname(), "www.")
}

var (
	reHref     = regexp.MustCompile(`(?i)href\s*=\s*["']([^"'#]+)["']`)
	reEmail    = regexp.MustCompile(`(?i)\b[a-z0-9][a-z0-9._%+\-]{0,63}@[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9\-]{0,61}[a-z0-9])?)*\.[a-z]{2,24}\b`)
	reObfAt    = regexp.MustCompile(`(?i)\b([a-z0-9._%+\-]{1,64})\s*(?:\[at\]|\(at\)|\{at\}|\s+at\s+)\s*([a-z0-9\-]{1,63})\s*(?:\[dot\]|\(dot\)|\{dot\}|\s+dot\s+|\.)\s*([a-z]{2,24}(?:\s*(?:\[dot\]|\(dot\)|\.)\s*[a-z]{2,10})?)\b`)
	reCF       = regexp.MustCompile(`data-cfemail="([0-9a-fA-F]+)"`)
	reTel      = regexp.MustCompile(`(?i)href\s*=\s*["']tel:([^"']+)["']`)
	rePhone    = regexp.MustCompile(`(?:\+|\b00|\b0)?\d[\d \-().]{7,16}\d\b`) // checked by NormPhone
	reTitle    = regexp.MustCompile(`(?is)<title[^>]*>(.*?)</title>`)
	reMetaDesc = regexp.MustCompile(`(?is)<meta[^>]+(?:name|property)\s*=\s*["'](?:og:)?description["'][^>]*content\s*=\s*["']([^"']*)["']`)
	reScript   = regexp.MustCompile(`(?is)<(script|style|noscript|svg)[^>]*>.*?</(script|style|noscript|svg)>`)
	reTag      = regexp.MustCompile(`(?s)<[^>]+>`)
	reSpace    = regexp.MustCompile(`\s+`)
	contactish = regexp.MustCompile(`(?i)contact|about|team|reach|connect|get-in-touch|enquir|inquir|support|impressum|location|visit`)
)

// junk email patterns: image names, placeholders and tracking services.
var junkEmail = []string{"example.com", "example.org", "domain.com", "email.com", "yourdomain", "yoursite", "sentry", "wixpress.com", "@2x", "@3x",
	".png", ".jpg", ".jpeg", ".gif", ".webp", ".svg", ".css", ".js", "u003e", "noreply", "no-reply", "donotreply", "test@", "user@", "name@", "email@", "your@", "you@"}

// JunkEmail reports addresses that are almost never real contacts.
func JunkEmail(e string, extra []string) bool {
	l := strings.ToLower(e)
	for _, j := range append(junkEmail, extra...) {
		if j = strings.ToLower(strings.TrimSpace(j)); j != "" && strings.Contains(l, j) {
			return true
		}
	}
	local := l[:max(0, strings.Index(l, "@"))]
	if len(local) >= 20 && isHexish(local) { // tracking ids like 5f2b3c…@
		return true
	}
	return false
}

func isHexish(s string) bool {
	n := 0
	for _, r := range s {
		if (r >= '0' && r <= '9') || (r >= 'a' && r <= 'f') {
			n++
		}
	}
	return n*10 >= len(s)*9
}

func decodeCF(hexs string) string {
	b, err := hex.DecodeString(hexs)
	if err != nil || len(b) < 2 {
		return ""
	}
	k := b[0]
	out := make([]byte, len(b)-1)
	for i := 1; i < len(b); i++ {
		out[i-1] = b[i] ^ k
	}
	return string(out)
}

// Extract pulls emails, phones and social links from one page.
func Extract(raw string, s *Site, junk []string) {
	body := html.UnescapeString(raw)
	add := func(list *[]string, v string) {
		for _, x := range *list {
			if x == v {
				return
			}
		}
		*list = append(*list, v)
	}
	for _, m := range reCF.FindAllStringSubmatch(raw, -1) {
		if e := decodeCF(m[1]); reEmail.MatchString(e) {
			add(&s.Emails, strings.ToLower(e))
		}
	}
	decoded, _ := url.QueryUnescape(strings.ReplaceAll(body, "%40", "@"))
	if decoded == "" {
		decoded = body
	}
	for _, e := range reEmail.FindAllString(decoded, -1) {
		e = strings.ToLower(strings.Trim(e, ".-_"))
		if !JunkEmail(e, junk) {
			add(&s.Emails, e)
		}
	}
	text := reSpace.ReplaceAllString(reTag.ReplaceAllString(reScript.ReplaceAllString(body, " "), " "), " ")
	for _, m := range reObfAt.FindAllStringSubmatch(text, -1) {
		dom := strings.NewReplacer("[dot]", ".", "(dot)", ".", "{dot}", ".", " dot ", ".", " ", "").Replace(m[2] + "." + m[3])
		e := strings.ToLower(m[1] + "@" + dom)
		if reEmail.MatchString(e) && !JunkEmail(e, junk) {
			add(&s.Emails, e)
		}
	}
	for _, m := range reTel.FindAllStringSubmatch(raw, -1) {
		if p := NormPhone(m[1], "91"); p != "" {
			add(&s.Phones, p)
		}
	}
	for _, m := range rePhone.FindAllString(text, 20) {
		if p := NormPhone(m, "91"); p != "" {
			add(&s.Phones, p)
		}
	}
	for _, m := range reHref.FindAllStringSubmatch(raw, -1) {
		h := strings.TrimSpace(m[1])
		l := strings.ToLower(h)
		switch {
		case s.Instagram == "" && strings.Contains(l, "instagram.com/") && !strings.Contains(l, "/p/") && !strings.Contains(l, "/reel"):
			s.Instagram = h
		case s.Facebook == "" && (strings.Contains(l, "facebook.com/") || strings.Contains(l, "fb.com/")) && !strings.Contains(l, "sharer"):
			s.Facebook = h
		case s.LinkedIn == "" && strings.Contains(l, "linkedin.com/") && !strings.Contains(l, "shareArticle"):
			s.LinkedIn = h
		case s.WhatsApp == "" && (strings.Contains(l, "wa.me/") || strings.Contains(l, "api.whatsapp.com/send") || strings.Contains(l, "whatsapp://send")):
			s.WhatsApp = h
		case s.YouTube == "" && strings.Contains(l, "youtube.com/") && !strings.Contains(l, "/embed"):
			s.YouTube = h
		case s.X == "" && (strings.Contains(l, "twitter.com/") || strings.Contains(l, "//x.com/")) && !strings.Contains(l, "intent"):
			s.X = h
		}
	}
	if s.Title == "" {
		if m := reTitle.FindStringSubmatch(raw); m != nil {
			s.Title = strings.TrimSpace(html.UnescapeString(reSpace.ReplaceAllString(m[1], " ")))
		}
	}
	if s.Description == "" {
		if m := reMetaDesc.FindStringSubmatch(raw); m != nil {
			s.Description = strings.TrimSpace(html.UnescapeString(m[1]))
		}
	}
	if len(s.Text) < 4000 {
		s.Text = strings.TrimSpace(s.Text + " " + text)
		if len(s.Text) > 4000 {
			s.Text = s.Text[:4000]
		}
	}
}

// NormPhone gives a phone number in +<country><number> form, or "".
func NormPhone(p, country string) string {
	d := strings.Map(func(r rune) rune {
		if r >= '0' && r <= '9' {
			return r
		}
		return -1
	}, p)
	plus := strings.HasPrefix(strings.TrimSpace(p), "+") || strings.HasPrefix(strings.TrimSpace(p), "00")
	d = strings.TrimPrefix(d, "00")
	switch {
	case len(d) == 10 && !plus && country == "91" && d[0] >= '6':
		return "+91" + d
	case len(d) == 11 && d[0] == '0' && country == "91" && d[1] >= '6':
		return "+91" + d[1:]
	case len(d) == 12 && strings.HasPrefix(d, "91") && d[2] >= '6':
		return "+" + d
	case plus && len(d) >= 8 && len(d) <= 15:
		return "+" + d
	case len(d) == 10 && !plus && country != "" && country != "91":
		return "+" + country + d
	}
	return ""
}

// Crawl reads a site's home page and up to extra contact-like pages on the
// same site.
func (f *Fetcher) Crawl(ctx context.Context, site string, extra int, junk []string) Site {
	s := Site{URL: NormURL(site)}
	if s.URL == "" {
		s.Error = "no website"
		return s
	}
	home, err := f.Get(ctx, s.URL)
	if err != nil && strings.HasPrefix(s.URL, "https://") { // some small sites have no TLS
		if alt, err2 := f.Get(ctx, "http://"+strings.TrimPrefix(s.URL, "https://")); err2 == nil {
			home, err = alt, nil
		}
	}
	if err != nil {
		s.Error = shortErr(err)
		s.Domain = Domain(s.URL)
		return s
	}
	s.URL, s.Status = home.URL, home.Status
	s.OK = home.Status >= 200 && home.Status < 300
	s.HTTPS = strings.HasPrefix(home.URL, "https://")
	s.Domain = Domain(home.URL)
	s.Pages = []string{home.URL}
	Extract(home.HTML, &s, junk)
	base, _ := url.Parse(home.URL)
	var links []string
	seen := map[string]bool{home.URL: true}
	for _, m := range reHref.FindAllStringSubmatch(home.HTML, -1) {
		u, err := base.Parse(strings.TrimSpace(m[1]))
		if err != nil || (u.Scheme != "http" && u.Scheme != "https") || Domain(u.String()) != s.Domain {
			continue
		}
		u.Fragment = ""
		if !contactish.MatchString(u.Path) || seen[u.String()] {
			continue
		}
		seen[u.String()] = true
		links = append(links, u.String())
	}
	sort.SliceStable(links, func(i, j int) bool { // contact pages first
		return strings.Contains(strings.ToLower(links[i]), "contact") && !strings.Contains(strings.ToLower(links[j]), "contact")
	})
	for _, l := range links[:min(len(links), extra)] {
		if ctx.Err() != nil {
			break
		}
		if p, err := f.Get(ctx, l); err == nil && p.Status < 400 {
			s.Pages = append(s.Pages, p.URL)
			Extract(p.HTML, &s, junk)
		}
	}
	// Emails on the site's own domain first: they're the business's.
	sort.SliceStable(s.Emails, func(i, j int) bool {
		return Domain(s.Emails[i]) == s.Domain && Domain(s.Emails[j]) != s.Domain
	})
	return s
}

func shortErr(err error) string {
	m := err.Error()
	switch {
	case errors.Is(err, ErrPrivate):
		return "private address"
	case strings.Contains(m, "no such host"):
		return "domain doesn't exist"
	case strings.Contains(m, "timeout") || strings.Contains(m, "deadline"):
		return "site didn't answer"
	case strings.Contains(m, "certificate"):
		return "bad security certificate"
	case strings.Contains(m, "refused"):
		return "connection refused"
	}
	if len(m) > 120 {
		m = m[:120]
	}
	return fmt.Sprint(m)
}

// Client is the fetcher's HTTP client: public addresses only, at most
// five redirects. Workflow HTTP request blocks use it.
func (f *Fetcher) Client() *http.Client { return f.httpc() }
