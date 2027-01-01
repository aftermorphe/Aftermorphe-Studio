// Package integrations keeps the API keys for Studio's generative providers
// (OpenAI, Google, ElevenLabs, Suno, Seedance and so on). Keys are pasted in
// Studio's Integrations page and saved together, as one JSON value, in a
// Secret Manager secret that Studio may write; older versions are destroyed
// on every save. A key set as a server setting (environment variable) is the
// fallback, so existing deployments keep working.
package integrations

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/kling"
)

// SecretAPI is the part of a Secret Manager client the store needs.
type SecretAPI interface {
	Latest(ctx context.Context, name string) (string, error)
	AddVersion(ctx context.Context, name, value string) (string, error)
	DestroyOthers(ctx context.Context, name, keep string) error
}

// Field is one value a provider needs.
type Field struct {
	Key    string `json:"key"`
	Label  string `json:"label"`
	Secret bool   `json:"secret"`           // shown only as its last 4 characters
	Env    string `json:"env,omitempty"`    // server setting used when Studio has no value
	Hint   string `json:"hint,omitempty"`   // placeholder text
	Digits bool   `json:"digits,omitempty"` // only digits allowed (an ID)
	// Optional secrets don't hold back Ready; Required plain fields do.
	Optional bool `json:"optional,omitempty"`
	Required bool `json:"required,omitempty"`
}

// Cap is something a provider is used for; Live means Studio uses it today.
type Cap struct {
	Label string `json:"label"`
	Live  bool   `json:"live"`
	Note  string `json:"note,omitempty"` // shown instead of "in use" / "coming"
}

// Provider describes one integration.
type Provider struct {
	ID     string  `json:"id"`
	Name   string  `json:"name"`
	Blurb  string  `json:"blurb"`
	Docs   string  `json:"docs"` // where to create a key
	Caps   []Cap   `json:"caps"`
	Fields []Field `json:"fields"`
	// Setup are short steps shown with the keys; "{origin}" is Studio's address.
	Setup []string `json:"setup,omitempty"`
	test  func(ctx context.Context, c *http.Client, v func(string) string) error
}

// Testable reports whether Studio can check the key with a free API call.
func (p Provider) Testable() bool { return p.test != nil }

// Providers lists every integration Studio offers, in display order.
var Providers = []Provider{
	{ID: "openai", Name: "OpenAI", Blurb: "GPT Image for the Generate page; Sora for video later.",
		Docs:   "https://platform.openai.com/api-keys",
		Caps:   []Cap{{Label: "Images", Live: true}, {Label: "Video (Sora)"}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "OPENAI_API_KEY", Hint: "sk-..."}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://api.openai.com/v1"
			}
			return probe(ctx, c, base+"/models", map[string]string{"Authorization": "Bearer " + v("key")})
		}},
	{ID: "muse", Name: "Meta Muse (Model API)", Blurb: "Muse Video 2 for project videos: clips from your @images, @videos and @voice references, with sound. Billed by Meta per second of video.",
		Docs:   "https://dev.meta.ai",
		Caps:   []Cap{{Label: "Video (Muse Video 2)", Live: true}, {Label: "Voice in the video", Live: true}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "META_MODEL_API_KEY", Hint: "LLM_..."}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://api.meta.ai/v1"
			}
			// Asking for a job that doesn't exist costs nothing: a 404 means
			// the key was accepted.
			err := probe(ctx, c, base+"/videos/studio-key-check", map[string]string{"Authorization": "Bearer " + v("key")})
			if err != nil && strings.Contains(err.Error(), "404") {
				return nil
			}
			return err
		}},
	{ID: "kling", Name: "Kling AI", Blurb: "Kling 4.5 (cheap 480p drafts, finished in 1080p when you like one), 4.0 and 4.0 Flash for project videos, with sound. Billed by Kling per second from prepaid API units, which are separate from a Kling app subscription.",
		Docs:   "https://kling.ai/dev/api-key",
		Caps:   []Cap{{Label: "Video (Kling 4.5 and 4.0)", Live: true}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "KLING_API_KEY"}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = kling.DefaultBase
			}
			return (&kling.Client{Key: func() string { return v("key") }, Base: base, HTTP: c}).Check(ctx)
		}},
	{ID: "meta", Name: "Meta (Instagram & Ads)", Blurb: "Aftermorphe's system user token: audits, and posting to Instagram from Studio and Claude.",
		Docs: "https://business.facebook.com/latest/settings/system_users",
		Caps: []Cap{{Label: "Audits", Live: true}, {Label: "Instagram publishing", Live: true}, {Label: "Instagram insights", Live: true}},
		Fields: []Field{{Key: "token", Label: "System user token", Secret: true, Env: "META_ACCESS_TOKEN", Hint: "EAA..."},
			{Key: "account", Label: "Instagram account ID to post to", Env: "META_PUBLISH_IG", Hint: "17841...", Digits: true},
			{Key: "adAccount", Label: "Aftermorphe's own ad account ID (for Analytics)", Env: "META_OWN_AD_ACCOUNT", Hint: "1632...", Digits: true}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://graph.facebook.com/v25.0"
			}
			return probe(ctx, c, base+"/me?fields=id", map[string]string{"Authorization": "Bearer " + v("token")})
		}},
	{ID: "google", Name: "Google AI (Gemini API)", Blurb: "Gemini helps prepare posts: it checks images, writes captions and voiceover scripts, records voiceovers and finds images and skills by meaning. These run on the free tier; image and video generation (Veo, Imagen, Nano Banana) need billing turned on in Google AI Studio.",
		Docs: "https://aistudio.google.com/apikey",
		Caps: []Cap{{Label: "Image checks for posts", Live: true}, {Label: "Captions and scripts", Live: true}, {Label: "Voiceovers", Live: true},
			{Label: "Search by meaning", Live: true}, {Label: "Video (Veo)", Note: "needs billing"}, {Label: "Images (Imagen, Nano Banana)", Note: "needs billing"}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "GEMINI_API_KEY", Hint: "AIza..."}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://generativelanguage.googleapis.com/v1beta"
			}
			return probe(ctx, c, base+"/models?pageSize=1", map[string]string{"x-goog-api-key": v("key")})
		}},
	{ID: "elevenlabs", Name: "ElevenLabs", Blurb: "Project voices: stock voices, cloned voices (a paid ElevenLabs plan) and voiceovers. The key needs Voices and Text to Speech access.",
		Docs:   "https://elevenlabs.io/app/settings/api-keys",
		Caps:   []Cap{{Label: "Voiceovers", Live: true}, {Label: "Voice cloning", Live: true}, {Label: "Music"}, {Label: "Sound effects"}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "ELEVENLABS_API_KEY"}},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://api.elevenlabs.io/v1"
			}
			return probe(ctx, c, base+"/user", map[string]string{"xi-api-key": v("key")})
		}},
	{ID: "razorpay", Name: "Razorpay", Blurb: "Payment gateway: clients pay invoices online by UPI, card or netbanking from their invoice link, and Studio records the payment.",
		Docs: "https://dashboard.razorpay.com/app/website-app-settings/api-keys",
		Caps: []Cap{{Label: "Invoice payments", Live: true}, {Label: "Payments recorded automatically", Live: true}},
		Fields: []Field{{Key: "keyId", Label: "Key ID", Required: true, Env: "RAZORPAY_KEY_ID", Hint: "rzp_live_... (or rzp_test_... to try it)"},
			{Key: "keySecret", Label: "Key secret", Secret: true, Env: "RAZORPAY_KEY_SECRET"},
			{Key: "webhookSecret", Label: "Webhook secret (optional, recommended)", Secret: true, Optional: true, Env: "RAZORPAY_WEBHOOK_SECRET", Hint: "The secret you type when adding the webhook"}},
		Setup: []string{
			"In the Razorpay Dashboard, go to Account & Settings → API keys and generate a key. Paste the Key ID and Key secret here.",
			"Optional but recommended: in Account & Settings → Webhooks, add {origin}/api/public/razorpay/webhook with the events payment.captured, order.paid and qr_code.credited, choose a secret, and paste the same secret here. Then payments are recorded even if the client closes the page straight after paying.",
			"Leave the IP whitelist off: Studio runs on Google Cloud Run, whose addresses change. Use rzp_test_ keys first to try a payment with Razorpay's test cards, then switch to live keys.",
		},
		test: func(ctx context.Context, c *http.Client, v func(string) string) error {
			base := strings.TrimRight(v("base"), "/")
			if base == "" {
				base = "https://api.razorpay.com/v1"
			}
			auth := base64.StdEncoding.EncodeToString([]byte(strings.TrimSpace(v("keyId")) + ":" + strings.TrimSpace(v("keySecret"))))
			return probe(ctx, c, base+"/payments?count=1", map[string]string{"Authorization": "Basic " + auth})
		}},
	{ID: "suno", Name: "Suno", Blurb: "Songs and background music. Suno has no official public API, so this takes the key and address of the API service you use.",
		Docs: "https://suno.com",
		Caps: []Cap{{Label: "Music"}},
		Fields: []Field{{Key: "key", Label: "API key", Secret: true, Env: "SUNO_API_KEY"},
			{Key: "base", Label: "API address", Env: "SUNO_API_BASE", Hint: "https://..."}}},
	{ID: "seedance", Name: "Seedance (BytePlus ModelArk)", Blurb: "ByteDance's Seedance video models.",
		Docs:   "https://console.byteplus.com/ark",
		Caps:   []Cap{{Label: "Video"}},
		Fields: []Field{{Key: "key", Label: "ModelArk API key", Secret: true, Env: "SEEDANCE_API_KEY"}}},
}

// Find returns a provider by id.
func Find(id string) (Provider, bool) {
	for _, p := range Providers {
		if p.ID == id {
			return p, true
		}
	}
	return Provider{}, false
}

func (p Provider) field(key string) (Field, bool) {
	for _, f := range p.Fields {
		if f.Key == key {
			return f, true
		}
	}
	return Field{}, false
}

// Store holds the keys. With no API or Name, keys live in memory only.
type Store struct {
	API     SecretAPI
	Name    string              // Secret Manager secret, e.g. STUDIO_INTEGRATIONS
	Getenv  func(string) string // os.Getenv; nil means no server settings
	HTTP    *http.Client        // for Test
	OnWarn  func(msg string, err error)
	MaxAge  time.Duration     // how long a read is trusted (default 2 minutes; other instances may have saved)
	BaseFor map[string]string // tests: provider id -> base URL for Test

	mu   sync.Mutex
	vals map[string]map[string]string
	at   time.Time
}

// Persistent reports whether keys survive a restart.
func (s *Store) Persistent() bool { return s != nil && s.API != nil && s.Name != "" }

func notFound(err error) bool {
	m := err.Error()
	return strings.Contains(m, "404") || strings.Contains(m, "NOT_FOUND") || strings.Contains(strings.ToLower(m), "not found")
}

// load refreshes the cached values when they're older than MaxAge.
func (s *Store) load(ctx context.Context) map[string]map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	age := s.MaxAge
	if age == 0 {
		age = 2 * time.Minute
	}
	if s.vals != nil && (!s.Persistent() || time.Since(s.at) < age) {
		return s.vals
	}
	if s.vals == nil {
		s.vals = map[string]map[string]string{}
	}
	if !s.Persistent() {
		return s.vals
	}
	raw, err := s.API.Latest(ctx, s.Name)
	switch {
	case err != nil && notFound(err):
		s.vals, s.at = map[string]map[string]string{}, time.Now()
	case err != nil:
		if s.OnWarn != nil {
			s.OnWarn("reading integration keys", err)
		}
		// keep the last values; try again on the next read
	default:
		v := map[string]map[string]string{}
		if strings.TrimSpace(raw) != "" && json.Unmarshal([]byte(raw), &v) != nil && s.OnWarn != nil {
			s.OnWarn("integration keys secret isn't valid JSON", nil)
		}
		s.vals, s.at = v, time.Now()
	}
	return s.vals
}

// Get returns a provider's value: the one saved in Studio, else the server setting.
func (s *Store) Get(id, key string) string {
	if s == nil {
		return ""
	}
	if v := s.load(context.Background())[id][key]; v != "" {
		return v
	}
	if p, ok := Find(id); ok {
		if f, ok := p.field(key); ok && f.Env != "" && s.Getenv != nil {
			return strings.TrimSpace(s.Getenv(f.Env))
		}
	}
	return ""
}

// Getter returns a func that reads one value, for clients that take a key func.
func (s *Store) Getter(id, key string) func() string { return func() string { return s.Get(id, key) } }

// FieldView is a field as the Integrations page shows it.
type FieldView struct {
	Field
	Set    bool   `json:"set"`
	Source string `json:"source,omitempty"` // "studio" or "server"
	Shown  string `json:"shown,omitempty"`  // last 4 characters of a secret, or a plain value
}

// View is a provider as the Integrations page shows it.
type View struct {
	Provider
	Fields   []FieldView `json:"fields"`
	Ready    bool        `json:"ready"` // every secret field has a value
	Testable bool        `json:"testable"`
}

func shown(f Field, v string) string {
	if !f.Secret {
		return v
	}
	if len(v) <= 8 {
		return "••••"
	}
	return "••••" + v[len(v)-4:]
}

// List returns every provider with what's set, never revealing a secret.
func (s *Store) List(ctx context.Context) []View {
	vals := s.load(ctx)
	out := make([]View, 0, len(Providers))
	for _, p := range Providers {
		v := View{Provider: p, Ready: true, Testable: p.Testable()}
		for _, f := range p.Fields {
			fv := FieldView{Field: f}
			if x := vals[p.ID][f.Key]; x != "" {
				fv.Set, fv.Source, fv.Shown = true, "studio", shown(f, x)
			} else if f.Env != "" && s.Getenv != nil {
				if x := strings.TrimSpace(s.Getenv(f.Env)); x != "" {
					fv.Set, fv.Source, fv.Shown = true, "server", shown(f, x)
				}
			}
			if (f.Secret && !f.Optional || f.Required) && !fv.Set {
				v.Ready = false
			}
			v.Fields = append(v.Fields, fv)
		}
		out = append(out, v)
	}
	return out
}

// MaxValue is the longest value Studio stores.
const MaxValue = 4000

// Set saves new values for a provider. Fields left out (or empty) keep their
// current value; use Clear to remove a provider's keys.
func (s *Store) Set(ctx context.Context, id string, in map[string]string) error {
	p, ok := Find(id)
	if !ok {
		return fmt.Errorf("no integration called %q", id)
	}
	clean := map[string]string{}
	for k, v := range in {
		f, ok := p.field(k)
		if !ok {
			return fmt.Errorf("%s has no field %q", p.Name, k)
		}
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		if len(v) > MaxValue || strings.ContainsAny(v, "\r\n") {
			return fmt.Errorf("%s doesn't look right", f.Label)
		}
		if f.Digits && strings.Trim(v, "0123456789") != "" {
			return fmt.Errorf("%s should be digits only", f.Label)
		}
		if k == "base" && !strings.HasPrefix(v, "https://") {
			return errors.New("the API address must start with https://")
		}
		clean[k] = v
	}
	if len(clean) == 0 {
		return errors.New("paste a value to save")
	}
	return s.change(ctx, func(all map[string]map[string]string) {
		cur := all[id]
		if cur == nil {
			cur = map[string]string{}
		}
		for k, v := range clean {
			cur[k] = v
		}
		all[id] = cur
	})
}

// Clear removes every value Studio saved for a provider (server settings stay).
func (s *Store) Clear(ctx context.Context, id string) error {
	if _, ok := Find(id); !ok {
		return fmt.Errorf("no integration called %q", id)
	}
	return s.change(ctx, func(all map[string]map[string]string) { delete(all, id) })
}

func (s *Store) change(ctx context.Context, fn func(map[string]map[string]string)) error {
	s.mu.Lock()
	s.at = time.Time{} // re-read before changing, so another instance's save isn't lost
	s.mu.Unlock()
	cur := s.load(ctx)
	next := map[string]map[string]string{}
	for k, m := range cur {
		c := map[string]string{}
		for f, v := range m {
			c[f] = v
		}
		next[k] = c
	}
	fn(next)
	if s.Persistent() {
		b, _ := json.Marshal(next)
		ver, err := s.API.AddVersion(ctx, s.Name, string(b))
		if err != nil {
			return fmt.Errorf("couldn't save to Secret Manager: %w", err)
		}
		if err := s.API.DestroyOthers(ctx, s.Name, ver); err != nil && s.OnWarn != nil {
			s.OnWarn("destroying old integration key versions", err)
		}
	}
	s.mu.Lock()
	s.vals, s.at = next, time.Now()
	s.mu.Unlock()
	return nil
}

// Test checks a provider's key with a free read-only API call.
func (s *Store) Test(ctx context.Context, id string) error {
	p, ok := Find(id)
	if !ok {
		return fmt.Errorf("no integration called %q", id)
	}
	if p.test == nil {
		return errors.New("Studio can't test this key yet; it's saved and will be used when the feature arrives")
	}
	for _, f := range p.Fields {
		if f.Secret && s.Get(id, f.Key) == "" {
			return fmt.Errorf("add the %s first", f.Label)
		}
	}
	c := s.HTTP
	if c == nil {
		c = &http.Client{Timeout: 15 * time.Second}
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	return p.test(ctx, c, func(k string) string {
		if k == "base" && s.BaseFor[id] != "" {
			return s.BaseFor[id]
		}
		return s.Get(id, k)
	})
}

func probe(ctx context.Context, c *http.Client, u string, hdr map[string]string) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return err
	}
	for k, v := range hdr {
		req.Header.Set(k, v)
	}
	res, err := c.Do(req)
	if err != nil {
		return fmt.Errorf("couldn't reach the provider: %w", err)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 1<<16))
	switch {
	case res.StatusCode/100 == 2:
		return nil
	case res.StatusCode == 401 || res.StatusCode == 403 || res.StatusCode == 400:
		return fmt.Errorf("the provider rejected the key (%s)", res.Status)
	default:
		return fmt.Errorf("the provider answered %s", res.Status)
	}
}
