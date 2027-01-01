// Package httpapi wires the HTTP routes: the public site, the Studio app,
// the authenticated CRM API and the public lead form endpoint.
package httpapi

import (
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/aftermorphe/aftermorphe-studio/internal/razorpay"
	"io/fs"
	"log/slog"
	"mime"
	"net"
	"net/http"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/ai"
	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/eleven"
	"github.com/aftermorphe/aftermorphe-studio/internal/fx"
	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
	"github.com/aftermorphe/aftermorphe-studio/internal/integrations"
	"github.com/aftermorphe/aftermorphe-studio/internal/kling"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
	"github.com/aftermorphe/aftermorphe-studio/internal/muse"
	"github.com/aftermorphe/aftermorphe-studio/internal/ratelimit"
)

// Deps are the server's collaborators.
type Deps struct {
	Store         *leads.Store
	Coll          *coll.Store // clients, campaigns, invoices, content, tasks, website
	Google        *google.Client
	Sessions      auth.Sessions
	AdminEmail    string
	Passwords     auth.PasswordStore
	Mailer        Mailer // nil: no password-reset emails
	PublicURL     string // base for emailed links
	AI            *ai.Client
	Keys          *integrations.Store // API keys from the Integrations page; nil: server settings only
	Razorpay      *razorpay.Client    // payment gateway for invoices; nil: built from Keys
	Ledger        ledger.Store        // payments database; nil: in memory (nothing kept, no online payments)
	Images        *imagegen.Client    // OpenAI Image API; nil or no key: image generation off
	Gemini        *gemini.Client      // Gemini API for the post assistant; nil or no key: off
	Meta          *meta.Client        // Graph API for audits; nil or no token: audits use uploaded exports only
	Muse          *muse.Client        // Meta Model API (Muse Video 2); nil: built from Keys
	Kling         *kling.Client       // Kling video API; nil: built from Keys
	Eleven        *eleven.Client      // ElevenLabs voices; nil: built from Keys
	ImageCapUSD   float64             // monthly image spend cap in USD (0 = no cap)
	ImageDaily    int                 // most images a day (0 = no limit)
	Site          fs.FS               // public website files
	Studio        fs.FS               // Studio app files
	AllowedOrigin string
	TrustProxy    bool
	SyncEvery     time.Duration // max age of the lead cache before a request triggers a Notion sync
	// SchedulerEvery is how often this instance looks for scheduled posts
	// that are due (0: never; the cron link still works).
	SchedulerEvery time.Duration
	Log            *slog.Logger
	FXBase         string // exchange-rate API base (tests only)
}

type server struct {
	Deps
	loginLimit  *ratelimit.Limiter
	formLimit   *ratelimit.Limiter
	payLimit    *ratelimit.Limiter
	aiLimit     *ratelimit.Limiter
	forgotLimit *ratelimit.Limiter
	resetLimit  *ratelimit.Limiter
	mcpLimit    *ratelimit.Limiter
	imgLimit    *ratelimit.Limiter
	auditLimit  *ratelimit.Limiter // client uploads on audit pages
	auditCache  auditCacheT
	site        *static
	studio      *static

	siteMu   sync.Mutex
	siteBody map[string]any
	siteAt   time.Time

	imgMu       sync.Mutex
	imgPending  int          // images being generated right now, counted against the daily limit
	thumbs      thumbCache   // history thumbnails from Drive
	assets      assetSet     // Drive files listed in client projects (thumbnails allowed)
	publishing  sync.Map     // post ids being published by this instance
	dueMu       sync.Mutex   // one scheduled-posts run at a time
	payMu       sync.Mutex   // one invoice's payments changed at a time
	payeeMoved  atomic.Bool  // payment details are out of Notion
	tamperAlert atomic.Int64 // when the last "payment details failed their check" email went
	qrImages    qrCache      // Razorpay QR images
	bookMu      sync.Mutex   // one calendar booking at a time, so slots can't be double-booked
	igCache     igCacheT     // Instagram page data
	hitLimit    *ratelimit.Limiter
	web         webTracker // website visits not yet saved
	fx          fx.Rates   // USD→INR by day
	anCache     sync.Map   // analytics by range
	embeds      embedCache // search-by-meaning vectors
	igNames     sync.Map   // Instagram account ID -> @username
	shotBusy    sync.Map   // video shots being checked, or drafts being finished, right now
}

// New returns the root handler.
// newHook lets tests reach the server behind New.
var newHook func(*server)

func New(d Deps) (http.Handler, error) {
	if d.Log == nil {
		d.Log = slog.Default()
	}
	if d.Google == nil {
		d.Google = &google.Client{}
	}
	if d.Images == nil {
		d.Images = &imagegen.Client{}
	}
	if d.Keys == nil {
		d.Keys = &integrations.Store{}
	}
	if d.Razorpay == nil {
		d.Razorpay = &razorpay.Client{KeyID: d.Keys.Getter("razorpay", "keyId"), KeySecret: d.Keys.Getter("razorpay", "keySecret"), WebhookSecret: d.Keys.Getter("razorpay", "webhookSecret")}
	}
	if d.Muse == nil {
		d.Muse = &muse.Client{Key: d.Keys.Getter("muse", "key")}
	}
	if d.Kling == nil {
		d.Kling = &kling.Client{Key: d.Keys.Getter("kling", "key")}
	}
	if d.Eleven == nil {
		d.Eleven = &eleven.Client{Key: d.Keys.Getter("elevenlabs", "key")}
	}
	if d.Ledger == nil {
		d.Ledger = &ledger.Memory{}
	}
	if d.SyncEvery <= 0 {
		d.SyncEvery = 30 * time.Second
	}
	s := &server{
		Deps:        d,
		loginLimit:  ratelimit.New(8, time.Minute),     // 8 attempts, then 1 a minute
		formLimit:   ratelimit.New(5, 2*time.Minute),   // 5 submissions, then 1 every 2 minutes
		payLimit:    ratelimit.New(12, time.Minute),    // invoice payment attempts per visitor
		aiLimit:     ratelimit.New(20, 10*time.Second), // generous for one admin
		forgotLimit: ratelimit.New(3, 10*time.Minute),  // reset emails: 3, then 1 every 10 minutes
		resetLimit:  ratelimit.New(5, time.Minute),     // reset-link attempts
		mcpLimit:    ratelimit.New(60, time.Second),    // Claude connector: bursts of tool calls
		imgLimit:    ratelimit.New(6, time.Minute),     // image runs cost money: 6, then 1 a minute
		auditLimit:  ratelimit.New(10, time.Minute),
		hitLimit:    ratelimit.New(120, 2*time.Second), // website beacons
	}
	s.fx.Base = d.FXBase
	var err error
	if s.site, err = loadStatic(d.Site, true); err != nil {
		return nil, err
	}
	if s.studio, err = loadStatic(d.Studio, false); err != nil {
		return nil, err
	}

	if newHook != nil {
		newHook(s)
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /health", s.health) // Cloud Run reserves /healthz

	mux.HandleFunc("POST /api/public/lead", s.publicLead)
	mux.HandleFunc("GET /api/public/site", s.publicSite)
	mux.HandleFunc("POST /api/public/hit", s.publicHit)
	mux.HandleFunc("GET /api/public/inv/{id}/{sig}", s.invPublicData)
	mux.HandleFunc("POST /api/public/inv/{id}/{sig}/respond", s.invRespond)
	mux.HandleFunc("POST /api/public/inv/{id}/{sig}/pay", s.invPayStart)
	mux.HandleFunc("POST /api/public/inv/{id}/{sig}/paid", s.invPayDone)
	mux.HandleFunc("POST /api/public/inv/{id}/{sig}/qr", s.invQR)
	mux.HandleFunc("GET /api/public/inv/{id}/{sig}/qr/{qr}", s.invQRImage)
	mux.HandleFunc("POST /api/public/razorpay/webhook", s.razorpayWebhook)
	mux.HandleFunc("GET /i/{id}/{sig}", s.invPage)
	mux.HandleFunc("GET /a/{token}", s.auditPublic)
	mux.HandleFunc("GET /a/{token}/thumb/{id}", s.auditThumb)
	mux.HandleFunc("POST /a/{token}/request", s.auditRequest)
	mux.HandleFunc("GET /a/{token}/status", s.auditStatus)
	mux.HandleFunc("POST /a/{token}/upload", s.auditPublicUpload)
	mux.HandleFunc("POST /a/{token}/shared", s.auditPublicShared)
	mux.HandleFunc("GET /m/{exp}/{id}/{sig}/{name}", s.publicMedia) // signed media links for Instagram
	mux.HandleFunc("GET /c/{exp}/{id}/{sig}/{w}", s.cardPicture)    // signed pictures for Studio cards in Claude
	mux.HandleFunc("HEAD /m/{exp}/{id}/{sig}/{name}", s.publicMedia)
	mux.HandleFunc("POST /cron/publish/{key}", s.cronPublish) // Cloud Scheduler: publish due posts
	mux.HandleFunc("GET /cron/publish/{key}", s.cronPublish)
	mux.HandleFunc("POST /api/login", s.login)
	mux.HandleFunc("POST /api/logout", s.logout)
	mux.HandleFunc("POST /api/password/forgot", s.forgotPassword)
	mux.HandleFunc("POST /api/password/reset", s.resetPassword)
	mux.HandleFunc("/mcp", s.mcp) // Claude connector (own token auth, not the session)
	mux.HandleFunc("/mcp/{token}", s.mcp)

	api := http.NewServeMux()
	api.HandleFunc("GET /api/me", s.me)
	api.HandleFunc("GET /api/meta", s.meta)
	api.HandleFunc("POST /api/password/change", s.changePassword)
	api.HandleFunc("GET /api/specs", s.collSpecs)
	api.HandleFunc("GET /api/google/status", s.googleStatus)
	api.HandleFunc("GET /api/google/start", s.googleStart)
	api.HandleFunc("GET /api/google/callback", s.googleCallback)
	api.HandleFunc("POST /api/google/disconnect", s.googleDisconnect)
	api.HandleFunc("POST /api/google/email", s.googleEmail)
	api.HandleFunc("POST /api/google/meet", s.googleMeet)
	api.HandleFunc("GET /api/google/events", s.googleEvents)
	api.HandleFunc("GET /api/calendar", s.calendarEvents)
	api.HandleFunc("GET /api/calendar/slots", s.calendarSlots)
	api.HandleFunc("GET /api/calendar/zones", s.calendarZones)
	api.HandleFunc("POST /api/calendar/preview", s.calendarPreview)
	api.HandleFunc("POST /api/calendar/{id}/cancel", s.calendarCancel)
	api.HandleFunc("POST /api/calendar/{id}/move", s.calendarMove)
	api.HandleFunc("GET /api/google/files", s.googleFiles)
	api.HandleFunc("POST /api/google/files", s.googleUpload)
	api.HandleFunc("POST /api/uploads", s.uploadStart)
	api.HandleFunc("PUT /api/uploads/chunk", s.uploadChunk)
	api.HandleFunc("POST /api/uploads/status", s.uploadStatus)
	api.HandleFunc("DELETE /api/google/files/{id}", s.googleTrash)
	api.HandleFunc("POST /api/google/sheet", s.googleSheet)
	api.HandleFunc("GET /api/c", s.collAll)
	api.HandleFunc("GET /api/c/{key}", s.collList)
	api.HandleFunc("POST /api/c/{key}", s.collCreate)
	api.HandleFunc("PUT /api/c/{key}/{id}", s.collUpdate)
	api.HandleFunc("DELETE /api/c/{key}/{id}", s.collDelete)
	api.HandleFunc("GET /api/leads", s.listLeads)
	api.HandleFunc("POST /api/leads", s.createLead)
	api.HandleFunc("POST /api/leads/import", s.importLeads)
	api.HandleFunc("PUT /api/leads/{id}", s.updateLead)
	api.HandleFunc("PATCH /api/leads/{id}/stage", s.moveLead)
	api.HandleFunc("DELETE /api/leads/{id}", s.deleteLead)
	api.HandleFunc("GET /api/leads/{id}/activities", s.listActivities)
	api.HandleFunc("POST /api/leads/{id}/activities", s.addActivity)
	api.HandleFunc("POST /api/ai/qualify", s.aiQualify)
	api.HandleFunc("POST /api/ai/extract", s.aiExtract)
	api.HandleFunc("GET /api/connector", s.connectorInfo)
	api.HandleFunc("GET /api/skills", s.skillsList)
	api.HandleFunc("POST /api/skills/import", s.skillsImport)
	api.HandleFunc("POST /api/decks/pptx", s.deckPPTX)
	api.HandleFunc("POST /api/decks/preview", s.deckPreview)
	api.HandleFunc("POST /api/decks/drive", s.deckDrive)
	api.HandleFunc("GET /api/images/usage", s.imagesUsage)
	api.HandleFunc("POST /api/images/generate", s.imagesGenerate)
	api.HandleFunc("POST /api/images/edit", s.imagesEdit)
	api.HandleFunc("GET /api/images/thumb/{id}", s.imagesThumb)
	api.HandleFunc("POST /api/images/history/{id}/remove", s.imagesRemove)
	api.HandleFunc("GET /api/clients/{id}/project", s.projectGet)
	api.HandleFunc("POST /api/clients/{id}/setup", s.projectSetup)
	api.HandleFunc("POST /api/clients/{id}/files", s.projectUpload)
	api.HandleFunc("GET /api/instagram", s.instagramGet)
	api.HandleFunc("GET /api/instagram/endcard", s.endCardGet)
	api.HandleFunc("POST /api/instagram/endcard", s.endCardImport)
	api.HandleFunc("POST /api/posts/{id}/publish", s.postPublish)
	api.HandleFunc("GET /api/media", s.mediaLibrary)
	api.HandleFunc("GET /api/media/browse", s.mediaBrowse)
	api.HandleFunc("GET /api/media/video/{id}", s.mediaVideo)
	api.HandleFunc("GET /api/integrations", s.keysList)
	api.HandleFunc("PUT /api/integrations/{id}", s.keysSet)
	api.HandleFunc("DELETE /api/integrations/{id}", s.keysClear)
	api.HandleFunc("POST /api/integrations/{id}/test", s.keysTest)
	api.HandleFunc("GET /api/analytics", s.analyticsGet)
	api.HandleFunc("GET /api/assist/voices", s.assistVoices)
	api.HandleFunc("POST /api/assist/review", s.assistReview)
	api.HandleFunc("POST /api/assist/caption", s.assistCaption)
	api.HandleFunc("POST /api/assist/script", s.assistScript)
	api.HandleFunc("POST /api/assist/voiceover", s.assistVoiceover)
	api.HandleFunc("POST /api/assist/search", s.assistSearch)
	api.HandleFunc("POST /api/assist/check", s.assistCheck)
	api.HandleFunc("POST /api/assist/dictate", s.assistDictate)
	api.HandleFunc("GET /api/analytics/adaccounts", s.analyticsAdAccounts)
	api.HandleFunc("GET /api/ads/manage", s.adsManage)
	api.HandleFunc("POST /api/ads/change", s.adsChange)
	api.HandleFunc("GET /api/ads/prospect", s.adsProspect)
	api.HandleFunc("GET /api/ig/thumb/{id}", s.igThumbGet)
	api.HandleFunc("GET /api/inv/summary", s.invSummary)
	api.HandleFunc("GET /api/payments/status", s.paymentsStatus)
	api.HandleFunc("GET /api/google/browse", s.filesBrowse)
	api.HandleFunc("POST /api/google/folders", s.filesNewFolder)
	api.HandleFunc("POST /api/google/folders/{id}/rename", s.filesRename)
	api.HandleFunc("POST /api/google/tidy", s.filesTidy)
	api.HandleFunc("GET /api/inv/{id}/link", s.invLinkGet)
	api.HandleFunc("GET /api/inv/{id}/ledger", s.invLedger)
	api.HandleFunc("GET /api/payee", s.payeeGet)
	api.HandleFunc("PUT /api/payee", s.payeeSet)
	api.HandleFunc("GET /api/expenses", s.expensesGet)
	api.HandleFunc("GET /api/audits/meta", s.auditsMeta)
	api.HandleFunc("POST /api/audits/new", s.auditsNew)
	api.HandleFunc("GET /api/audits/{id}", s.auditGet)
	api.HandleFunc("POST /api/audits/{id}/pull", s.auditPull)
	api.HandleFunc("POST /api/audits/{id}/sync", s.auditSync)
	api.HandleFunc("POST /api/audits/{id}/upload", s.auditUpload)
	api.HandleFunc("POST /api/audits/{id}/analyze", s.auditAnalyze)
	api.HandleFunc("POST /api/audits/{id}/deck", s.auditDeck)
	api.HandleFunc("GET /api/vp", s.vpList)
	api.HandleFunc("POST /api/vp", s.vpCreate)
	api.HandleFunc("GET /api/vp/voices", s.vpVoices)
	api.HandleFunc("GET /api/vp/{id}", s.vpGet)
	api.HandleFunc("PUT /api/vp/{id}", s.vpUpdate)
	api.HandleFunc("POST /api/vp/{id}/assets", s.vpUpload)
	api.HandleFunc("POST /api/vp/{id}/import", s.vpImport)
	api.HandleFunc("POST /api/vp/{id}/estimate", s.vpEstimate)
	api.HandleFunc("POST /api/vp/{id}/shots", s.vpShotCreate)
	api.HandleFunc("POST /api/vp/{id}/voiceover", s.vpVoiceover)
	api.HandleFunc("POST /api/vp/{id}/render", s.vpRender)
	api.HandleFunc("GET /api/vp/shots/{sid}", s.vpShotGet)
	api.HandleFunc("POST /api/vp/shots/{sid}/final", s.vpShotFinal)
	api.HandleFunc("POST /api/vp/shots/{sid}/remove", s.vpShotRemove)
	api.HandleFunc("PUT /api/vp/assets/{aid}", s.vpAssetUpdate)
	api.HandleFunc("DELETE /api/vp/assets/{aid}", s.vpAssetDelete)
	api.HandleFunc("POST /api/vp/assets/{aid}/clone", s.vpClone)
	api.HandleFunc("GET /api/vp/media/{aid}", s.vpMedia)
	api.HandleFunc("GET /api/vp/poster/{aid}", s.vpPoster)
	api.HandleFunc("HEAD /api/vp/media/{aid}", s.vpMedia)
	mux.Handle("/api/", s.requireAuth(api))

	mux.HandleFunc("GET /studio/login", func(w http.ResponseWriter, r *http.Request) {
		if s.user(r) != "" {
			http.Redirect(w, r, "/studio/", http.StatusSeeOther)
			return
		}
		s.studio.serve(w, r, "login.html")
	})
	mux.HandleFunc("GET /studio/forgot", func(w http.ResponseWriter, r *http.Request) { s.studio.serve(w, r, "forgot.html") })
	mux.HandleFunc("GET /studio/reset", func(w http.ResponseWriter, r *http.Request) { s.studio.serve(w, r, "reset.html") })
	mux.HandleFunc("GET /studio/{file...}", func(w http.ResponseWriter, r *http.Request) {
		f := r.PathValue("file")
		if f == "" || f == "index.html" {
			if s.user(r) == "" {
				http.Redirect(w, r, "/studio/login", http.StatusSeeOther)
				return
			}
			f = "index.html"
		}
		s.studio.serve(w, r, f)
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			writeErr(w, http.StatusMethodNotAllowed, "Method not allowed.")
			return
		}
		f := strings.TrimPrefix(r.URL.Path, "/")
		if f == "" {
			f = "index.html"
		} else if path.Ext(f) == "" && s.site.has(f+".html") {
			f += ".html" // clean URLs: /privacy serves privacy.html
		}
		s.site.serve(w, r, f)
	})

	if d.SchedulerEvery > 0 {
		go s.schedulerLoop(d.SchedulerEvery)
		if d.Coll != nil {
			go s.webFlushLoop(2 * time.Minute)
			go s.moveMoneyLoop()
		}
	}
	return chain(mux, s.recoverer, s.logger, securityHeaders, gzipper), nil
}

func chain(h http.Handler, mws ...func(http.Handler) http.Handler) http.Handler {
	for i := len(mws) - 1; i >= 0; i-- {
		h = mws[i](h)
	}
	return h
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	s.Store.EnsureFresh(r.Context(), s.SyncEvery)
	ready, synced, err := s.Store.Status()
	out := map[string]any{"ok": true, "notionReady": ready, "syncedAt": synced}
	if err != nil {
		out["notionError"] = err.Error()
	}
	writeJSON(w, http.StatusOK, out)
}

// user returns the signed-in admin, or "" when there is no valid session or
// the password has changed since the session was issued.
func (s *server) user(r *http.Request) string {
	u, fp := s.Sessions.User(r)
	if u == "" {
		return ""
	}
	cur, err := s.Passwords.Current(r.Context())
	if err != nil {
		return u // password store unreachable: keep existing sessions working
	}
	if fp != cur.FP {
		return ""
	}
	return u
}

func (s *server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.user(r) == "" {
			writeErr(w, http.StatusUnauthorized, "Please sign in again.")
			return
		}
		// CSRF guard: browsers can't add custom headers to cross-site form posts.
		if r.Method != http.MethodGet && r.Header.Get("X-Studio") != "1" {
			writeErr(w, http.StatusForbidden, "Missing request header.")
			return
		}
		s.Store.EnsureFresh(r.Context(), s.SyncEvery)
		next.ServeHTTP(w, r)
	})
}

func (s *server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		for _, h := range []string{"X-Vercel-Forwarded-For", "Fly-Client-IP", "X-Real-IP"} {
			if v := r.Header.Get(h); v != "" {
				ip, _, _ := strings.Cut(v, ",")
				return strings.TrimSpace(ip)
			}
		}
		if xf := r.Header.Get("X-Forwarded-For"); xf != "" {
			ip, _, _ := strings.Cut(xf, ",")
			return strings.TrimSpace(ip)
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

// ---- JSON helpers ----

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

func writeErr(w http.ResponseWriter, code int, msg string) {
	writeJSON(w, code, map[string]string{"error": msg})
}

func readJSON(w http.ResponseWriter, r *http.Request, v any, limit int64) error {
	r.Body = http.MaxBytesReader(w, r.Body, limit)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return errors.New("the request body isn't valid JSON")
	}
	return nil
}

// ---- middleware ----

func (s *server) recoverer(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				s.Log.Error("panic", "err", logAny(v), "path", logStr(r.URL.Path))
				writeErr(w, http.StatusInternalServerError, "Something went wrong.")
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusWriter struct {
	http.ResponseWriter
	code int
}

func (w *statusWriter) WriteHeader(c int) { w.code = c; w.ResponseWriter.WriteHeader(c) }

// Unwrap lets http.ResponseController reach the real writer (to flush streams).
func (w *statusWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

func (s *server) logger(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		sw := &statusWriter{ResponseWriter: w, code: 200}
		next.ServeHTTP(sw, r)
		if strings.HasPrefix(r.URL.Path, "/api/") || sw.code >= 400 {
			path := r.URL.Path
			if strings.HasPrefix(path, "/mcp/") {
				path = "/mcp/[token]" // never log the connector token
			}
			s.Log.Info("req", "method", logStr(r.Method), "path", logStr(path), "status", sw.code, "ms", time.Since(start).Milliseconds())
		}
	})
}

func securityHeaders(next http.Handler) http.Handler {
	csp := strings.Join([]string{
		"default-src 'self'",
		"script-src 'self' 'unsafe-inline' https://cdnjs.cloudflare.com https://checkout.razorpay.com",
		"frame-src https://api.razorpay.com https://checkout.razorpay.com",
		"style-src 'self' 'unsafe-inline' https://fonts.googleapis.com",
		"font-src 'self' https://fonts.gstatic.com",
		"img-src 'self' data: blob: https:",
		"media-src 'self' data: blob: https://storage.googleapis.com", // ElevenLabs voice previews
		"connect-src 'self'",
		"frame-ancestors 'none'",
		"base-uri 'self'",
		"form-action 'self'",
	}, "; ")
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "strict-origin-when-cross-origin")
		h.Set("Permissions-Policy", "camera=(), microphone=(self), geolocation=()")
		h.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
		next.ServeHTTP(w, r)
	})
}

type gzipWriter struct {
	http.ResponseWriter
	gz *gzip.Writer
}

func (g gzipWriter) Write(b []byte) (int, error) { return g.gz.Write(b) }

// gzipper compresses API JSON. Static files are pre-compressed at startup.
func gzipper(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Streams (image progress) go out uncompressed so each line arrives at once.
		// Media goes out as stored, so Range requests (seeking a video) work.
		if !strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/api/vp/media/") || strings.HasPrefix(r.URL.Path, "/api/media/video/") || !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || wantsStream(r) {
			next.ServeHTTP(w, r)
			return
		}
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		gz, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
		defer gz.Close()
		next.ServeHTTP(gzipWriter{w, gz}, r)
	})
}

// ---- static files: loaded once, pre-gzipped, ETagged ----

type file struct {
	data, gz []byte
	etag     string
	ctype    string
}

type static struct {
	files  map[string]file
	public bool // safe for shared/CDN caches (the public site); Studio is not
}

func loadStatic(fsys fs.FS, public bool) (*static, error) {
	st := &static{files: map[string]file{}, public: public}
	if fsys == nil {
		return st, nil
	}
	err := fs.WalkDir(fsys, ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := fs.ReadFile(fsys, p)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(data)
		f := file{data: data, etag: `"` + hex.EncodeToString(sum[:8]) + `"`, ctype: mime.TypeByExtension(path.Ext(p))}
		if f.ctype == "" {
			f.ctype = "application/octet-stream"
		}
		if strings.HasPrefix(f.ctype, "text/") || strings.Contains(f.ctype, "javascript") || strings.Contains(f.ctype, "json") || strings.Contains(f.ctype, "svg") {
			var b strings.Builder
			gz, _ := gzip.NewWriterLevel(&b, gzip.BestCompression)
			_, _ = gz.Write(data)
			_ = gz.Close()
			if b.Len() < len(data) {
				f.gz = []byte(b.String())
			}
		}
		st.files[p] = f
		return nil
	})
	return st, err
}

func (st *static) has(name string) bool {
	_, ok := st.files[path.Clean(name)]
	return ok
}

func (st *static) serve(w http.ResponseWriter, r *http.Request, name string) {
	f, ok := st.files[path.Clean(name)]
	if !ok {
		if nf, ok := st.files["404.html"]; ok {
			w.Header().Set("Content-Type", nf.ctype)
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write(nf.data)
			return
		}
		http.NotFound(w, r)
		return
	}
	h := w.Header()
	h.Set("Content-Type", f.ctype)
	h.Set("ETag", f.etag)
	h.Add("Vary", "Accept-Encoding")
	switch {
	case st.public && strings.HasSuffix(name, ".html"):
		// Browsers revalidate (cheap 304 via ETag); the CDN serves the page from
		// the edge for 10 minutes and is purged on every deploy.
		h.Set("Cache-Control", "public, max-age=0, s-maxage=600, stale-while-revalidate=86400")
	case !st.public || strings.HasSuffix(name, ".html"):
		// Studio files: always revalidate (cheap 304 via ETag), so a deploy
		// is picked up on the next load instead of after the cache expires.
		h.Set("Cache-Control", "private, no-cache")
	default:
		h.Set("Cache-Control", "public, max-age=3600, s-maxage=86400, stale-while-revalidate=604800")
	}
	if r.Header.Get("If-None-Match") == f.etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	body := f.data
	if f.gz != nil && strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") {
		h.Set("Content-Encoding", "gzip")
		body = f.gz
	}
	_, _ = w.Write(body)
}
