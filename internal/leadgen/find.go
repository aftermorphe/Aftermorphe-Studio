package leadgen

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Finder looks up a decision maker's work email for a company domain with
// a paid service: AnyMail Finder (decision-maker search) or Hunter
// (domain search).
type Finder struct {
	Service string // anymailfinder, hunter
	Key     string
	Base    string // tests: replaces the service's address
	HTTP    *http.Client
}

// Person is who the finder found.
type Person struct {
	Email    string `json:"email"`
	Name     string `json:"name"`
	Title    string `json:"title"`
	LinkedIn string `json:"linkedin"`
	Status   string `json:"status"` // valid, review
}

// Categories are the roles a finder can look for.
func Categories() []string {
	return []string{"ceo", "marketing", "sales", "operations", "finance", "it", "hr", "engineering"}
}

// FinderServices are the supported services.
func FinderServices() []string { return []string{"anymailfinder", "findymail", "leadmagic", "hunter"} }

// ErrNotFound means the service found nobody for that role.
var ErrNotFound = errors.New("no decision maker found")

func (f *Finder) client() *http.Client {
	if f.HTTP != nil {
		return f.HTTP
	}
	return &http.Client{Timeout: 3 * time.Minute} // AnyMail Finder can take a while to verify
}

// roleTitles are the job titles each role category looks for.
var roleTitles = map[string][]string{
	"ceo":         {"CEO", "Founder", "Co-Founder", "Owner", "President", "Managing Director"},
	"marketing":   {"CMO", "Head of Marketing", "VP Marketing", "Marketing Director", "Growth Lead"},
	"sales":       {"Head of Sales", "VP Sales", "Sales Director", "Chief Revenue Officer"},
	"operations":  {"COO", "Head of Operations", "Operations Director"},
	"finance":     {"CFO", "Head of Finance", "Finance Director"},
	"it":          {"CTO", "Head of IT", "IT Director"},
	"hr":          {"Head of People", "HR Director", "CHRO"},
	"engineering": {"CTO", "VP Engineering", "Head of Engineering"},
}

// Find returns the decision maker for a role at a domain.
func (f *Finder) Find(ctx context.Context, domain, category string) (Person, error) {
	return f.FindNamed(ctx, domain, category, "")
}

// FindNamed is Find with the person's name when it's already known (from
// the website, say), which skips the role search where a service has one.
func (f *Finder) FindNamed(ctx context.Context, domain, category, name string) (Person, error) {
	domain = Domain(domain)
	if domain == "" {
		return Person{}, errors.New("no website domain to search")
	}
	if category == "" {
		category = "ceo"
	}
	switch strings.ToLower(f.Service) {
	case "anymailfinder":
		if name != "" { // AnyMail's person search would need its own endpoint; the role search is fine
			name = ""
		}
		base := firstNonEmpty(f.Base, "https://api.anymailfinder.com")
		body, _ := json.Marshal(map[string]any{"domain": domain, "decision_maker_category": []string{category}})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v5.1/find-email/decision-maker", bytes.NewReader(body))
		req.Header.Set("Authorization", f.Key)
		req.Header.Set("Content-Type", "application/json")
		var r struct {
			Email    string `json:"email"`
			Status   string `json:"email_status"`
			Name     string `json:"person_full_name"`
			Title    string `json:"person_job_title"`
			LinkedIn string `json:"person_linkedin_url"`
		}
		if err := f.do(req, &r); err != nil {
			return Person{}, err
		}
		if r.Email == "" || r.Status == "not_found" || r.Status == "blacklisted" {
			return Person{}, ErrNotFound
		}
		st := "valid"
		if r.Status != "valid" {
			st = "review"
		}
		return Person{Email: strings.ToLower(r.Email), Name: r.Name, Title: r.Title, LinkedIn: r.LinkedIn, Status: st}, nil
	case "hunter":
		base := firstNonEmpty(f.Base, "https://api.hunter.io")
		q := url.Values{"domain": {domain}, "type": {"personal"}, "limit": {"10"}, "api_key": {f.Key}}
		if category == "ceo" {
			q.Set("seniority", "executive")
		} else {
			dep := map[string]string{"operations": "management", "engineering": "it"}[category]
			q.Set("department", firstNonEmpty(dep, category))
		}
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+"/v2/domain-search?"+q.Encode(), nil)
		var r struct {
			Data struct {
				Emails []struct {
					Value        string `json:"value"`
					First        string `json:"first_name"`
					Last         string `json:"last_name"`
					Position     string `json:"position"`
					LinkedIn     string `json:"linkedin"`
					Confidence   int    `json:"confidence"`
					Verification struct {
						Status string `json:"status"`
					} `json:"verification"`
				} `json:"emails"`
			} `json:"data"`
		}
		if err := f.do(req, &r); err != nil {
			return Person{}, err
		}
		best := -1
		for i, e := range r.Data.Emails {
			if e.Value != "" && (best < 0 || e.Confidence > r.Data.Emails[best].Confidence) {
				best = i
			}
		}
		if best < 0 {
			return Person{}, ErrNotFound
		}
		e := r.Data.Emails[best]
		st := "review"
		if e.Verification.Status == "valid" && e.Confidence >= 80 {
			st = "valid"
		}
		return Person{Email: strings.ToLower(e.Value), Name: strings.TrimSpace(e.First + " " + e.Last), Title: e.Position, LinkedIn: e.LinkedIn, Status: st}, nil
	case "findymail":
		base := firstNonEmpty(f.Base, "https://app.findymail.com")
		title := ""
		if name == "" {
			body, _ := json.Marshal(map[string]any{"website": domain, "job_titles": roleTitles[category], "count": 1})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/search/employees", bytes.NewReader(body))
			f.bearer(req)
			var ppl []struct {
				Name     string `json:"name"`
				JobTitle string `json:"jobTitle"`
				LinkedIn string `json:"linkedinUrl"`
			}
			if err := f.do(req, &ppl); err != nil {
				return Person{}, err
			}
			if len(ppl) == 0 || ppl[0].Name == "" {
				return Person{}, ErrNotFound
			}
			name, title = ppl[0].Name, ppl[0].JobTitle
		}
		body, _ := json.Marshal(map[string]string{"name": name, "domain": domain})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/api/search/name", bytes.NewReader(body))
		f.bearer(req)
		var r struct {
			Contact struct {
				Name  string `json:"name"`
				Email string `json:"email"`
			} `json:"contact"`
		}
		if err := f.do(req, &r); err != nil {
			return Person{}, err
		}
		if r.Contact.Email == "" {
			return Person{}, ErrNotFound
		}
		return Person{Email: strings.ToLower(r.Contact.Email), Name: firstNonEmpty(r.Contact.Name, name), Title: title, Status: "valid"}, nil // Findymail returns verified emails only
	case "leadmagic":
		base := firstNonEmpty(f.Base, "https://api.leadmagic.io")
		title, linked := "", ""
		if name == "" {
			ts := roleTitles[category]
			if len(ts) == 0 {
				ts = roleTitles["ceo"]
			}
			body, _ := json.Marshal(map[string]string{"company_domain": domain, "job_title": ts[0]})
			req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/people/role-finder", bytes.NewReader(body))
			req.Header.Set("X-API-Key", f.Key)
			req.Header.Set("Content-Type", "application/json")
			var p struct {
				FullName string `json:"full_name"`
				JobTitle string `json:"job_title"`
				Profile  string `json:"profile_url"`
			}
			if err := f.do(req, &p); err != nil {
				return Person{}, err
			}
			if p.FullName == "" {
				return Person{}, ErrNotFound
			}
			name, title, linked = p.FullName, p.JobTitle, p.Profile
		}
		body, _ := json.Marshal(map[string]string{"full_name": name, "domain": domain})
		req, _ := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/people/email-finder", bytes.NewReader(body))
		req.Header.Set("X-API-Key", f.Key)
		req.Header.Set("Content-Type", "application/json")
		var r struct {
			Email  string `json:"email"`
			Status string `json:"status"`
		}
		if err := f.do(req, &r); err != nil {
			return Person{}, err
		}
		if r.Email == "" {
			return Person{}, ErrNotFound
		}
		st := "review"
		if r.Status == "valid" {
			st = "valid"
		}
		return Person{Email: strings.ToLower(r.Email), Name: name, Title: title, LinkedIn: linked, Status: st}, nil
	}
	return Person{}, fmt.Errorf("unknown email finder %q", f.Service)
}

func (f *Finder) bearer(req *http.Request) {
	req.Header.Set("Authorization", "Bearer "+f.Key)
	req.Header.Set("Content-Type", "application/json")
}

func (f *Finder) do(req *http.Request, out any) error {
	resp, err := f.client().Do(req)
	if err != nil {
		return fmt.Errorf("%s couldn't be reached", f.Service)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden:
		return fmt.Errorf("%s refused the API key: check it in Connections", f.Service)
	case resp.StatusCode == http.StatusPaymentRequired:
		return fmt.Errorf("%s says you're out of credits", f.Service)
	case resp.StatusCode >= 300:
		return fmt.Errorf("%s answered %d", f.Service, resp.StatusCode)
	}
	if err := json.Unmarshal(b, out); err != nil {
		return fmt.Errorf("%s sent an answer Studio couldn't read", f.Service)
	}
	return nil
}
