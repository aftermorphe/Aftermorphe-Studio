// Command server runs the Aftermorphe website and Studio CRM.
package main

import (
	"context"
	"errors"
	"github.com/aftermorphe/aftermorphe-studio/internal/ledger"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/ai"
	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/config"
	"github.com/aftermorphe/aftermorphe-studio/internal/gcp"
	"github.com/aftermorphe/aftermorphe-studio/internal/gemini"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/httpapi"
	"github.com/aftermorphe/aftermorphe-studio/internal/imagegen"
	"github.com/aftermorphe/aftermorphe-studio/internal/integrations"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/mail"
	"github.com/aftermorphe/aftermorphe-studio/internal/meta"
	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
	"github.com/aftermorphe/aftermorphe-studio/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "-healthcheck" {
		os.Exit(healthcheck())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	cfg, err := config.Load()
	if err != nil {
		log.Error("config", "err", err)
		os.Exit(1)
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	var repo leads.Repo
	if cfg.DevMemoryStore {
		log.Warn("DEV_MEMORY_STORE is on: leads live in memory and vanish on restart")
		repo = leads.NewMemRepo()
	} else if cfg.NotionLeadsDB != "" && cfg.NotionActivitiesDB != "" {
		repo = leads.NotionRepo{C: notion.New(cfg.NotionToken, ""), LeadsDB: cfg.NotionLeadsDB, ActivityDB: cfg.NotionActivitiesDB}
	} else {
		repo = &leads.AutoNotionRepo{C: notion.New(cfg.NotionToken, ""), Parent: cfg.NotionParentPage}
	}
	var backend coll.Backend
	if cfg.DevMemoryStore {
		backend = coll.NewMemBackend()
	} else {
		backend = &coll.NotionBackend{C: notion.New(cfg.NotionToken, ""), Parent: cfg.NotionParentPage}
	}
	collections := coll.NewStore(backend, log)
	store := leads.NewStore(repo, log)
	go store.Start(ctx, cfg.SyncInterval) // first sync runs in the background; the site is up immediately

	var passwords auth.PasswordStore
	if cfg.AdminPasswordSecret != "" {
		passwords = &auth.SecretStore{
			API:      &gcp.Secrets{Project: cfg.GCPProject},
			Name:     cfg.AdminPasswordSecret,
			Fallback: cfg.AdminPassword,
			OnWarn:   func(msg string, err error) { log.Warn(msg, "err", err) },
		}
	} else {
		ps, err := auth.NewStaticStore(cfg.AdminPassword)
		if err != nil {
			log.Error("admin password", "err", err)
			os.Exit(1)
		}
		passwords = ps
		log.Info("ADMIN_PASSWORD_SECRET not set: password changes last until the next restart")
	}
	var mailer httpapi.Mailer
	if cfg.SMTPUser != "" && cfg.SMTPPass != "" {
		mailer = mail.SMTP{Host: cfg.SMTPHost, Port: cfg.SMTPPort, User: cfg.SMTPUser, Pass: cfg.SMTPPass, From: cfg.MailFrom}
	}

	gc := &google.Client{ClientID: cfg.GoogleClientID, ClientSecret: cfg.GoogleClientSecret, RedirectURL: cfg.PublicURL + "/api/google/callback"}
	if cfg.GoogleTokenSecret != "" {
		gc.Store = google.SecretStore{API: &gcp.Secrets{Project: cfg.GCPProject}, Name: cfg.GoogleTokenSecret}
	} else {
		gc.Store = &google.MemStore{}
		if gc.Configured() {
			log.Warn("GOOGLE_TOKEN_SECRET not set: the Google connection is lost on restart")
		}
	}

	keys := &integrations.Store{Getenv: os.Getenv, OnWarn: func(msg string, err error) { log.Warn(msg, "err", err) }}
	if cfg.IntegrationsSecret != "" {
		keys.API, keys.Name = &gcp.Secrets{Project: cfg.GCPProject}, cfg.IntegrationsSecret
	} else {
		log.Info("INTEGRATIONS_SECRET not set: keys pasted on the Integrations page last until the next restart")
	}

	var money ledger.Store
	if cfg.DatabaseURL != "" {
		pg, err := ledger.Open(cfg.DatabaseURL)
		if err != nil {
			log.Error("payments database", "err", err)
			os.Exit(1)
		}
		pg.NeedSeal = true
		if cfg.PayeeKey != "" {
			if pg.Seal, err = ledger.NewSealer(cfg.PayeeKey); err != nil {
				log.Error("PAYEE_KEY", "err", err)
				os.Exit(1)
			}
		} else {
			log.Error("PAYEE_KEY not set: payment details can't be saved or shown on invoices until it is")
		}
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		if err := pg.Ping(ctx); err != nil {
			log.Error("payments database isn't answering yet (Studio keeps trying)", "err", err)
		} else {
			log.Info("payments database connected")
		}
		cancel()
		money = pg
	} else {
		log.Warn("DATABASE_URL not set: payments are kept in memory only and invoices take no online payments")
	}

	handler, err := httpapi.New(httpapi.Deps{
		Store:          store,
		Coll:           collections,
		Google:         gc,
		Sessions:       auth.Sessions{Secret: cfg.SessionSecret, Secure: cfg.SecureCookies},
		AdminEmail:     cfg.AdminEmail,
		Passwords:      passwords,
		Mailer:         mailer,
		PublicURL:      cfg.PublicURL,
		AI:             &ai.Client{Key: cfg.AnthropicKey, Model: cfg.AnthropicModel},
		Meta:           &meta.Client{Token: cfg.MetaToken, TokenFunc: keys.Getter("meta", "token"), Business: cfg.MetaBusiness, Version: cfg.MetaVersion, DiscoveryIG: cfg.MetaDiscoveryIG},
		Keys:           keys,
		Ledger:         money,
		Gemini:         &gemini.Client{KeyFunc: keys.Getter("google", "key")},
		Images:         &imagegen.Client{Key: cfg.OpenAIKey, KeyFunc: keys.Getter("openai", "key"), DraftModel: cfg.ImageDraftModel, FinalModel: cfg.ImageFinalModel, GPT2Model: cfg.ImageGPT2Model, DirectorModel: cfg.DirectorModel, Base: cfg.OpenAIBaseURL},
		ImageCapUSD:    cfg.ImageMonthlyCapUSD,
		ImageDaily:     cfg.ImageDailyLimit,
		Site:           web.Site(),
		Studio:         web.Studio(),
		AllowedOrigin:  cfg.AllowedOrigin,
		TrustProxy:     cfg.TrustProxy,
		SyncEvery:      cfg.SyncInterval,
		SchedulerEvery: time.Minute,
		Log:            log,
	})
	if err != nil {
		log.Error("static files", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      4 * time.Minute, // CSV imports wait on Notion's rate limit
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 16,
	}
	go func() {
		log.Info("listening", "addr", cfg.Addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Error("server", "err", err)
			stop()
		}
	}()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	_ = srv.Shutdown(shutdown)
	log.Info("stopped")
}

// healthcheck asks the running server for /health; the container's
// HEALTHCHECK uses it, since the distroless image has no shell or curl.
func healthcheck() int {
	port := 8080
	if p, err := strconv.Atoi(os.Getenv("PORT")); err == nil && p > 0 && p < 65536 {
		port = p
	}
	c := &http.Client{Timeout: 3 * time.Second}
	res, err := c.Get("http://127.0.0.1:" + strconv.Itoa(port) + "/health") // #nosec G704 -- loopback only, numeric port
	if err != nil {
		return 1
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
