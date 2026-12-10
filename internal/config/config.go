// Package config loads server settings from environment variables.
package config

import (
	"errors"

	"fmt"
	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"os"
	"sort"
	"strconv"
	"strings"
	"time"
)

// Config holds every setting the server needs. All values come from the
// environment so the same binary runs locally, in Docker and on Fly.io.
type Config struct {
	Addr string // listen address, e.g. ":8080"

	// DatabaseURL is the payments database (Postgres; on Supabase the session
	// pooler address). Without it payments are kept in memory only and the
	// invoice link takes no online payments.
	DatabaseURL string
	// PayeeKey encrypts the payment details in that database (base64 of 32
	// random bytes). With a database and no key, payment details can't be
	// saved or shown, so they're never stored in the clear.
	PayeeKey string

	// Notion: an internal integration token and the IDs of the databases
	// created by `go run ./cmd/notion-setup`.
	NotionToken        string
	NotionLeadsDB      string
	NotionActivitiesDB string
	NotionParentPage   string        // alternative to the two IDs: databases are found or created on this page
	SyncInterval       time.Duration // how often the in-memory cache pulls changes from Notion

	// Studio login. AdminPasswordHash is produced by `go run ./cmd/hashpw`.
	AdminEmail        string
	AdminPasswordHash string // kept for older deploys
	AdminPassword     string // plain password or PBKDF2 hash, from ADMIN_PASSWORD or ADMIN_PASSWORD_HASH
	// AdminPasswordSecret names a Secret Manager secret (e.g. ADMIN_PASSWORD)
	// that holds the password. When set, Studio reads it live and saves
	// password changes and resets to it.
	AdminPasswordSecret string
	GCPProject          string // optional; found automatically on Cloud Run

	// Email for password-reset links (Gmail: smtp.gmail.com + an app password).
	SMTPHost, SMTPUser, SMTPPass, MailFrom string
	SMTPPort                               int
	// Google connection (Gmail, Calendar, Drive, Sheets): an OAuth client and
	// the Secret Manager secret that stores the refresh token.
	GoogleClientID, GoogleClientSecret, GoogleTokenSecret string
	// IntegrationsSecret names the Secret Manager secret holding the API keys
	// pasted on Studio's Integrations page (e.g. STUDIO_INTEGRATIONS).
	IntegrationsSecret string

	// PublicURL is the site's address, used in emailed links, e.g. https://aftermorphe.in
	PublicURL     string
	SessionSecret []byte
	SecureCookies bool // false only for plain-http local development

	// Optional: enables "Qualify with Claude" and "Paste a DM" in Studio.
	AnthropicKey   string
	AnthropicModel string

	// Optional: OpenAI Image API for the Generate page and the image tools.
	OpenAIKey          string
	OpenAIBaseURL      string  // optional, e.g. a proxy; default https://api.openai.com/v1
	ImageDraftModel    string  // fast drafts (GPT Image 2.6 Flare)
	ImageFinalModel    string  // finals (GPT Image 2.6 Sunburst)
	ImageGPT2Model     string  // GPT Image 2, the third option
	MetaToken          string  // system user token for Instagram and Meta Ads audits
	MetaBusiness       string  // Aftermorphe Business Manager ID clients share assets with
	MetaVersion        string  // Graph API version
	MetaDiscoveryIG    string  // Studio's own Instagram account ID, for public previews of client accounts
	DirectorModel      string  // chat model that runs a skill as creative director
	ImageMonthlyCapUSD float64 // new runs stop once this month's spend reaches it
	ImageDailyLimit    int     // most images a day

	// TrustProxy uses the proxy's client-IP header (Fly-Client-IP or the first
	// X-Forwarded-For entry) for rate limiting. Turn on only behind a proxy.
	TrustProxy bool

	// DevMemoryStore runs without Notion, keeping leads in memory (lost on
	// restart). For local development and demos only.
	DevMemoryStore bool

	// AllowedOrigin restricts which site may post to the public lead form.
	// Empty means same-origin only.
	AllowedOrigin string
}

// Load reads the environment. It returns an error that lists every missing
// required variable at once, so a misconfigured deploy fails fast and clearly.
func Load() (Config, error) {
	c := Config{
		Addr:                env("ADDR", ":8080"),
		NotionToken:         os.Getenv("NOTION_TOKEN"),
		DatabaseURL:         strings.TrimSpace(os.Getenv("DATABASE_URL")),
		PayeeKey:            strings.TrimSpace(os.Getenv("PAYEE_KEY")),
		NotionLeadsDB:       normalizeID(os.Getenv("NOTION_LEADS_DB")),
		NotionActivitiesDB:  normalizeID(os.Getenv("NOTION_ACTIVITIES_DB")),
		NotionParentPage:    normalizeID(os.Getenv("NOTION_PARENT_PAGE")),
		AdminEmail:          strings.ToLower(strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))),
		AdminPasswordHash:   os.Getenv("ADMIN_PASSWORD_HASH"),
		AdminPasswordSecret: strings.TrimSpace(os.Getenv("ADMIN_PASSWORD_SECRET")),
		GCPProject:          strings.TrimSpace(os.Getenv("GCP_PROJECT")),
		SMTPUser:            strings.TrimSpace(os.Getenv("SMTP_USER")),
		SMTPPass:            strings.ReplaceAll(strings.TrimSpace(os.Getenv("SMTP_PASSWORD")), " ", ""), // Gmail shows app passwords in groups of 4
		MailFrom:            strings.TrimSpace(os.Getenv("MAIL_FROM")),
		PublicURL:           strings.TrimRight(strings.TrimSpace(os.Getenv("PUBLIC_URL")), "/"),
		GoogleClientID:      strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_ID")),
		GoogleClientSecret:  strings.TrimSpace(os.Getenv("GOOGLE_CLIENT_SECRET")),
		GoogleTokenSecret:   strings.TrimSpace(os.Getenv("GOOGLE_TOKEN_SECRET")),
		IntegrationsSecret:  strings.TrimSpace(os.Getenv("INTEGRATIONS_SECRET")),
		SessionSecret:       []byte(os.Getenv("SESSION_SECRET")),
		SecureCookies:       env("SECURE_COOKIES", "true") != "false",
		AnthropicKey:        strings.TrimSpace(os.Getenv("ANTHROPIC_API_KEY")),
		AnthropicModel:      env("ANTHROPIC_MODEL", "claude-sonnet-5-5"),
		OpenAIKey:           strings.TrimSpace(os.Getenv("OPENAI_API_KEY")),
		OpenAIBaseURL:       strings.TrimRight(strings.TrimSpace(os.Getenv("OPENAI_BASE_URL")), "/"),
		ImageDraftModel:     env("OPENAI_IMAGE_DRAFT_MODEL", "gpt-image-2.6-flare"),
		ImageFinalModel:     env("OPENAI_IMAGE_FINAL_MODEL", "gpt-image-2.6-sunburst"),
		ImageGPT2Model:      env("OPENAI_IMAGE_GPT2_MODEL", "gpt-image-2"),
		MetaToken:           strings.TrimSpace(os.Getenv("META_ACCESS_TOKEN")),
		MetaBusiness:        strings.TrimSpace(os.Getenv("META_BUSINESS_ID")),
		MetaVersion:         env("META_GRAPH_VERSION", "v25.0"),
		MetaDiscoveryIG:     strings.TrimSpace(os.Getenv("META_DISCOVERY_IG")),
		DirectorModel:       env("OPENAI_DIRECTOR_MODEL", "chat-latest"),
		AllowedOrigin:       strings.TrimRight(os.Getenv("ALLOWED_ORIGIN"), "/"),
		TrustProxy:          env("TRUST_PROXY", "false") == "true",
		DevMemoryStore:      env("DEV_MEMORY_STORE", "false") == "true",
	}
	secs, err := strconv.Atoi(env("SYNC_INTERVAL_SECONDS", "30"))
	if err != nil || secs < 5 {
		return c, errors.New("SYNC_INTERVAL_SECONDS must be a whole number of at least 5")
	}
	c.SyncInterval = time.Duration(secs) * time.Second

	capUSD, err := strconv.ParseFloat(env("IMAGE_MONTHLY_CAP_USD", "25"), 64)
	if err != nil || capUSD < 0 {
		return c, errors.New("IMAGE_MONTHLY_CAP_USD must be a number of dollars, e.g. 25")
	}
	c.ImageMonthlyCapUSD = capUSD
	daily, err := strconv.Atoi(env("IMAGE_DAILY_LIMIT", "50"))
	if err != nil || daily < 0 {
		return c, errors.New("IMAGE_DAILY_LIMIT must be a whole number, e.g. 50")
	}
	c.ImageDailyLimit = daily

	if p := os.Getenv("PORT"); p != "" && os.Getenv("ADDR") == "" { // Vercel, Render, Cloud Run
		c.Addr = ":" + p
	}
	c.AdminPassword = strings.TrimSpace(os.Getenv("ADMIN_PASSWORD"))
	if c.AdminPassword == "" {
		c.AdminPassword = strings.TrimSpace(c.AdminPasswordHash)
	}
	if c.AdminPassword != "" && !auth.IsHash(c.AdminPassword) && len([]rune(c.AdminPassword)) < 12 {
		return c, errors.New("ADMIN_PASSWORD: use a password of at least 12 characters")
	}
	if c.SMTPUser != "" {
		c.SMTPHost = env("SMTP_HOST", "smtp.gmail.com")
		port, err := strconv.Atoi(env("SMTP_PORT", "587"))
		if err != nil {
			return c, errors.New("SMTP_PORT must be a number")
		}
		c.SMTPPort = port
	}
	required := map[string]string{
		"ADMIN_EMAIL": c.AdminEmail,
	}
	if c.AdminPasswordSecret == "" {
		required["ADMIN_PASSWORD (or ADMIN_PASSWORD_SECRET)"] = c.AdminPassword
	}
	if !c.DevMemoryStore {
		required["NOTION_TOKEN"] = c.NotionToken
		if c.NotionParentPage == "" {
			required["NOTION_PARENT_PAGE (or NOTION_LEADS_DB)"] = c.NotionLeadsDB
			required["NOTION_PARENT_PAGE (or NOTION_ACTIVITIES_DB)"] = c.NotionActivitiesDB
		}
	}
	var missing []string
	for name, v := range required {
		if v == "" {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		return c, fmt.Errorf("missing required environment variables: %s", strings.Join(missing, ", "))
	}
	if len(c.SessionSecret) < 32 {
		return c, errors.New("SESSION_SECRET must be at least 32 characters (try: openssl rand -hex 32)")
	}
	return c, nil
}

func env(k, def string) string {
	if v := strings.TrimSpace(os.Getenv(k)); v != "" {
		return v
	}
	return def
}

// normalizeID accepts a Notion ID with or without dashes, or a full Notion URL,
// and returns the bare 32-character ID.
func normalizeID(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.LastIndex(s, "/"); i >= 0 {
		s = s[i+1:]
	}
	if i := strings.Index(s, "?"); i >= 0 {
		s = s[:i]
	}
	s = strings.ReplaceAll(s, "-", "")
	if len(s) > 32 {
		s = s[len(s)-32:]
	}
	return s
}

// NormalizeID is exported for the setup command.
func NormalizeID(s string) string { return normalizeID(s) }
