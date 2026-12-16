package leadgen

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

type fakeDNS map[string][]*net.MX

func (f fakeDNS) LookupMX(_ context.Context, d string) ([]*net.MX, error) {
	if d == "slow.example" {
		return nil, &net.DNSError{Err: "timeout", IsTimeout: true}
	}
	if mx, ok := f[d]; ok {
		return mx, nil
	}
	return nil, &net.DNSError{Err: "no such host", IsNotFound: true}
}
func (f fakeDNS) LookupHost(_ context.Context, d string) ([]string, error) {
	if d == "aonly.in" {
		return []string{"1.2.3.4"}, nil
	}
	return nil, errors.New("no such host")
}

func TestValidate(t *testing.T) {
	dns := fakeDNS{"sfwgym.in": {{Host: "aspmx.l.google.com.", Pref: 1}}, "gmail.com": {{Host: "gmail-smtp-in.l.google.com.", Pref: 5}},
		"refuses.in": {{Host: ".", Pref: 0}}, "corp.com": {{Host: "corp-com.mail.protection.outlook.com.", Pref: 0}}}
	v := &Validator{DNS: dns, Rules: Defaults}
	ctx := context.Background()
	cases := []struct{ email, site, status, why string }{
		{"Owner@SFWGym.in", "https://www.sfwgym.in", "valid", "looks deliverable"},
		{"info@sfwgym.in", "sfwgym.in", "valid", "shared inbox"},
		{"sfwgym@gmail.com", "sfwgym.in", "valid", "free email provider"},
		{"a@mailinator.com", "", "invalid", "disposable"},
		{"x@refuses.in", "", "invalid", "null MX"},
		{"x@nowhere-domain.in", "", "invalid", "doesn't receive email"},
		{"x@aonly.in", "", "review", "no MX record"},
		{"x@slow.example", "", "review", "couldn't check"},
		{"logo@2x.png", "", "invalid", "junk"},
		{"name@example.com", "", "invalid", "junk"},
		{"bad..dots@sfwgym.in", "", "invalid", "not a valid"},
		{"sales@corp.com", "https://other.in", "valid", "not on the website's domain"},
	}
	for _, c := range cases {
		r := v.Validate(ctx, c.email, c.site)
		if r.Status != c.status || !strings.Contains(strings.Join(r.Reasons, "|"), c.why) {
			t.Errorf("%s: %s %v (score %d)", c.email, r.Status, r.Reasons, r.Score)
		}
	}
	if r := v.Validate(ctx, "owner@corp.com", ""); r.Provider != "Microsoft 365" {
		t.Errorf("provider %q", r.Provider)
	}
	strict := &Validator{DNS: dns, Rules: Rules{RolePrefixes: Defaults.RolePrefixes, FreeProviders: Defaults.FreeProviders, Blocked: []string{"competitor.in"}}}
	if r := strict.Validate(ctx, "info@sfwgym.in", ""); r.Status != "review" {
		t.Errorf("role not reviewed: %s", r.Status)
	}
	if r := strict.Validate(ctx, "a@competitor.in", ""); r.Status != "invalid" {
		t.Errorf("blocked domain: %s", r.Status)
	}
	best, all := v.Best(ctx, []string{"x@nowhere-domain.in", "info@sfwgym.in", "owner@sfwgym.in"}, "sfwgym.in")
	if best.Email != "owner@sfwgym.in" || len(all) != 3 {
		t.Errorf("best: %+v", best)
	}
}

func TestExtractAndCrawl(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte(`<html><head><title>SFW The Gym | Ahmedabad</title><meta name="description" content="Best gym in Navrangpura"></head><body>
		<a href="/contact-us">Contact</a><a href="/blog/post-1">Blog</a><a href="https://instagram.com/sfwgym">IG</a><a href="https://wa.me/919876543210">WA</a>
		<img src="logo@2x.png"> Write to hello [at] sfwgym [dot] in or call 098765 43210 <a href="mailto:owner@sfwgym.in?subject=hi">mail</a>
		<span class="__cf_email__" data-cfemail="ba d5 d4 df c8 fa c9 dc cd dd c3 d7 94 d3 d4" >x</span></body></html>`))
	})
	mux.HandleFunc("/contact-us", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = w.Write([]byte(`<p>Bookings: bookings@sfwgym.in · +91 99887 76655 · <a href="tel:+919000011111">Call</a></p>`))
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	f := &Fetcher{AllowPrivate: true}
	s := f.Crawl(context.Background(), srv.URL, 3, nil)
	if !s.OK || s.Title != "SFW The Gym | Ahmedabad" || s.Description != "Best gym in Navrangpura" {
		t.Fatalf("site: %+v", s)
	}
	got := strings.Join(s.Emails, ",")
	for _, want := range []string{"owner@sfwgym.in", "hello@sfwgym.in", "bookings@sfwgym.in"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %s in %s", want, got)
		}
	}
	if strings.Contains(got, "2x") || strings.Contains(got, "?subject") {
		t.Errorf("junk email: %s", got)
	}
	phones := strings.Join(s.Phones, ",")
	for _, want := range []string{"+919876543210", "+919988776655", "+919000011111"} {
		if !strings.Contains(phones, want) {
			t.Errorf("missing phone %s in %s", want, phones)
		}
	}
	if s.Instagram != "https://instagram.com/sfwgym" || s.WhatsApp != "https://wa.me/919876543210" || len(s.Pages) != 2 {
		t.Errorf("links/pages: %+v", s)
	}
	// private addresses are refused unless allowed
	if s := (&Fetcher{}).Crawl(context.Background(), srv.URL, 1, nil); s.OK || s.Error == "" {
		t.Errorf("private address crawled: %+v", s)
	}
	if NormPhone("098765 43210", "91") != "+919876543210" || NormPhone("12345", "91") != "" || NormPhone("+44 20 7946 0958", "91") != "+442079460958" {
		t.Error("phones")
	}
	if Domain("https://www.Sfwgym.in/contact") != "sfwgym.in" || Domain("a@b.co.in") != "b.co.in" {
		t.Error("domain")
	}
}

func TestVerifier(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		e := r.URL.Query().Get("email")
		res := map[string]string{"good@x.in": "valid", "bad@x.in": "invalid", "maybe@x.in": "catchall"}[e]
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "result": res})
	}))
	defer srv.Close()
	v := &Verifier{Service: "neverbounce", Key: "k", Base: srv.URL}
	for e, want := range map[string]string{"good@x.in": "valid", "bad@x.in": "invalid", "maybe@x.in": "review"} {
		if r, err := v.Verify(context.Background(), e); err != nil || r.Status != want {
			t.Errorf("%s: %+v %v", e, r, err)
		}
	}
	if _, err := (&Verifier{Service: "nope", Key: "k"}).Verify(context.Background(), "a@b.in"); err == nil {
		t.Error("unknown service accepted")
	}
}

func TestFinder(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/v5.1/find-email/decision-maker":
			if r.Header.Get("Authorization") != "k" {
				w.WriteHeader(401)
				return
			}
			var in struct {
				Domain string   `json:"domain"`
				Cat    []string `json:"decision_maker_category"`
			}
			_ = json.NewDecoder(r.Body).Decode(&in)
			if in.Domain != "sfwgym.in" || in.Cat[0] != "ceo" {
				_, _ = w.Write([]byte(`{"email":null,"email_status":"not_found"}`))
				return
			}
			_, _ = w.Write([]byte(`{"email":"Priya@sfwgym.in","email_status":"valid","person_full_name":"Priya Shah","person_job_title":"Founder"}`))
		case r.URL.Path == "/v2/domain-search":
			if r.URL.Query().Get("seniority") != "executive" {
				_, _ = w.Write([]byte(`{"data":{"emails":[]}}`))
				return
			}
			_, _ = w.Write([]byte(`{"data":{"emails":[{"value":"a@x.in","confidence":60},{"value":"boss@x.in","first_name":"Ravi","last_name":"K","position":"CEO","confidence":95,"verification":{"status":"valid"}}]}}`))
		}
	}))
	defer srv.Close()
	am := Finder{Service: "anymailfinder", Key: "k", Base: srv.URL}
	p, err := am.Find(t.Context(), "https://www.sfwgym.in/contact", "ceo")
	if err != nil || p.Email != "priya@sfwgym.in" || p.Name != "Priya Shah" || p.Status != "valid" {
		t.Fatalf("anymail: %+v %v", p, err)
	}
	if _, err := am.Find(t.Context(), "other.in", "ceo"); err != ErrNotFound {
		t.Fatalf("not found: %v", err)
	}
	if _, err := (&Finder{Service: "anymailfinder", Key: "bad", Base: srv.URL}).Find(t.Context(), "sfwgym.in", "ceo"); err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("bad key: %v", err)
	}
	h := Finder{Service: "hunter", Key: "k", Base: srv.URL}
	p, err = h.Find(t.Context(), "x.in", "ceo")
	if err != nil || p.Email != "boss@x.in" || p.Name != "Ravi K" || p.Status != "valid" {
		t.Fatalf("hunter: %+v %v", p, err)
	}
	if _, err := h.Find(t.Context(), "x.in", "sales"); err != ErrNotFound {
		t.Fatalf("hunter none: %v", err)
	}
}
