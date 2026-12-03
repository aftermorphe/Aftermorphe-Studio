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

	// Notion: an internal integration token and the IDs of the databases
	// created by `go run ./cmd/notion-setup`.
	NotionToken        string
	NotionLeadsDB      string
	NotionActivitiesDB string
	NotionParentPage   string        // alternative to the two IDs: databases are found or created on this page
	SyncInterval       time.Duration // how often the in-memory cache pulls changes from Notion

	// Studio login. AdminPasswordHash is produced by `go run ./cmd/hashpw`.
	AdminEmail        string
	AdminPasswordHash string // or set ADMIN_PASSWORD and it is hashed at start-up
	SessionSecret     []byte
	SecureCookies     bool // false only for plain-http local development

	// Optional: enables "Qualify with Claude" and "Paste a DM" in Studio.
	AnthropicKey   string
	AnthropicModel string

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
		Addr:               env("ADDR", ":8080"),
		NotionToken:        os.Getenv("NOTION_TOKEN"),
		NotionLeadsDB:      normalizeID(os.Getenv("NOTION_LEADS_DB")),
		NotionActivitiesDB: normalizeID(os.Getenv("NOTION_ACTIVITIES_DB")),
		NotionParentPage:   normalizeID(os.Getenv("NOTION_PARENT_PAGE")),
		AdminEmail:         strings.ToLower(strings.TrimSpace(os.Getenv("ADMIN_EMAIL"))),
		AdminPasswordHash:  os.Getenv("ADMIN_PASSWORD_HASH"),
		SessionSecret:      []byte(os.Getenv("SESSION_SECRET")),
		SecureCookies:      env("SECURE_COOKIES", "true") != "false",
		AnthropicKey:       os.Getenv("ANTHROPIC_API_KEY"),
		AnthropicModel:     env("ANTHROPIC_MODEL", "claude-sonnet-5-5"),
		AllowedOrigin:      strings.TrimRight(os.Getenv("ALLOWED_ORIGIN"), "/"),
		TrustProxy:         env("TRUST_PROXY", "false") == "true",
		DevMemoryStore:     env("DEV_MEMORY_STORE", "false") == "true",
	}
	secs, err := strconv.Atoi(env("SYNC_INTERVAL_SECONDS", "30"))
	if err != nil || secs < 5 {
		return c, errors.New("SYNC_INTERVAL_SECONDS must be a whole number of at least 5")
	}
	c.SyncInterval = time.Duration(secs) * time.Second

	if p := os.Getenv("PORT"); p != "" && os.Getenv("ADDR") == "" { // Vercel, Render, Cloud Run
		c.Addr = ":" + p
	}
	if c.AdminPasswordHash == "" && os.Getenv("ADMIN_PASSWORD") != "" {
		h, err := auth.HashPassword(os.Getenv("ADMIN_PASSWORD"))
		if err != nil {
			return c, fmt.Errorf("ADMIN_PASSWORD: %w", err)
		}
		c.AdminPasswordHash = h
	}
	required := map[string]string{
		"ADMIN_EMAIL": c.AdminEmail,
		"ADMIN_PASSWORD (or ADMIN_PASSWORD_HASH)": c.AdminPasswordHash,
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
