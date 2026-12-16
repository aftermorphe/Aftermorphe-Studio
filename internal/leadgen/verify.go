package leadgen

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Verifier checks a mailbox with a paid service (NeverBounce, ZeroBounce,
// MillionVerifier or Hunter). Studio's own checks can't see whether a
// mailbox exists; these services can.
type Verifier struct {
	Service string // neverbounce, zerobounce, millionverifier, hunter
	Key     string
	Base    string // tests: replaces the service's address
	HTTP    *http.Client
}

// Verified is a service's verdict mapped onto Studio's three buckets.
type Verified struct {
	Status string `json:"status"` // valid, review, invalid
	Result string `json:"result"` // the service's own word
}

var services = map[string]string{
	"neverbounce":     "https://api.neverbounce.com/v4/single/check",
	"zerobounce":      "https://api.zerobounce.net/v2/validate",
	"millionverifier": "https://api.millionverifier.com/api/v3/",
	"hunter":          "https://api.hunter.io/v2/email-verifier",
}

// Services lists the supported services.
func Services() []string { return []string{"neverbounce", "zerobounce", "millionverifier", "hunter"} }

// Verify checks one address.
func (v *Verifier) Verify(ctx context.Context, email string) (Verified, error) {
	svc := strings.ToLower(strings.TrimSpace(v.Service))
	base, ok := services[svc]
	if !ok {
		return Verified{}, fmt.Errorf("pick an email verifier in Connections → API keys → Email verifier (%s)", strings.Join(Services(), ", "))
	}
	if v.Key == "" {
		return Verified{}, fmt.Errorf("add the %s API key in Connections → API keys → Email verifier", svc)
	}
	if v.Base != "" {
		base = v.Base
	}
	q := url.Values{}
	switch svc {
	case "neverbounce":
		q.Set("key", v.Key)
		q.Set("email", email)
	case "zerobounce":
		q.Set("api_key", v.Key)
		q.Set("email", email)
		q.Set("ip_address", "")
	case "millionverifier":
		q.Set("api", v.Key)
		q.Set("email", email)
		q.Set("timeout", "10")
	case "hunter":
		q.Set("api_key", v.Key)
		q.Set("email", email)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"?"+q.Encode(), nil)
	if err != nil {
		return Verified{}, err
	}
	hc := v.HTTP
	if hc == nil {
		hc = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := hc.Do(req)
	if err != nil {
		return Verified{}, fmt.Errorf("%s: %w", svc, err)
	}
	defer res.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil || res.StatusCode >= 400 {
		return Verified{}, fmt.Errorf("%s answered %s", svc, res.Status)
	}
	word := ""
	switch svc {
	case "neverbounce":
		word, _ = m["result"].(string)
		if st, _ := m["status"].(string); st != "" && st != "success" {
			msg, _ := m["message"].(string)
			return Verified{}, fmt.Errorf("neverbounce: %s", firstNonEmpty(msg, st))
		}
	case "zerobounce":
		word, _ = m["status"].(string)
		if e, _ := m["error"].(string); e != "" {
			return Verified{}, fmt.Errorf("zerobounce: %s", e)
		}
	case "millionverifier":
		word, _ = m["result"].(string)
		if e, _ := m["error"].(string); e != "" {
			return Verified{}, fmt.Errorf("millionverifier: %s", e)
		}
	case "hunter":
		if d, _ := m["data"].(map[string]any); d != nil {
			word, _ = d["status"].(string)
		}
	}
	word = strings.ToLower(word)
	st := "review"
	switch word {
	case "valid", "ok", "deliverable":
		st = "valid"
	case "invalid", "disposable", "spamtrap", "abuse", "do_not_mail", "undeliverable":
		st = "invalid"
	}
	return Verified{Status: st, Result: word}, nil
}

func firstNonEmpty(v ...string) string {
	for _, x := range v {
		if strings.TrimSpace(x) != "" {
			return x
		}
	}
	return ""
}
