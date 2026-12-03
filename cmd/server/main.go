// Command server runs the Aftermorphe website and Studio CRM.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/aftermorphe/aftermorphe-studio/internal/ai"
	"github.com/aftermorphe/aftermorphe-studio/internal/auth"
	"github.com/aftermorphe/aftermorphe-studio/internal/canva"
	"github.com/aftermorphe/aftermorphe-studio/internal/coll"
	"github.com/aftermorphe/aftermorphe-studio/internal/config"
	"github.com/aftermorphe/aftermorphe-studio/internal/gcp"
	"github.com/aftermorphe/aftermorphe-studio/internal/google"
	"github.com/aftermorphe/aftermorphe-studio/internal/httpapi"
	"github.com/aftermorphe/aftermorphe-studio/internal/leads"
	"github.com/aftermorphe/aftermorphe-studio/internal/mail"
	"github.com/aftermorphe/aftermorphe-studio/internal/notion"
	"github.com/aftermorphe/aftermorphe-studio/web"
)

func main() {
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

	cc := &canva.Client{ClientID: cfg.CanvaClientID, ClientSecret: cfg.CanvaClientSecret, RedirectURL: cfg.PublicURL + "/api/canva/callback"}
	if cfg.CanvaTokenSecret != "" {
		cc.Store = canva.SecretStore{API: &gcp.Secrets{Project: cfg.GCPProject}, Name: cfg.CanvaTokenSecret}
	} else {
		cc.Store = &canva.MemStore{}
		if cc.Configured() {
			log.Warn("CANVA_TOKEN_SECRET not set: the Canva connection is lost on restart")
		}
	}

	handler, err := httpapi.New(httpapi.Deps{
		Store:         store,
		Coll:          collections,
		Google:        gc,
		Canva:         cc,
		Sessions:      auth.Sessions{Secret: cfg.SessionSecret, Secure: cfg.SecureCookies},
		AdminEmail:    cfg.AdminEmail,
		Passwords:     passwords,
		Mailer:        mailer,
		PublicURL:     cfg.PublicURL,
		AI:            &ai.Client{Key: cfg.AnthropicKey, Model: cfg.AnthropicModel, Base: cfg.AnthropicBase},
		Site:          web.Site(),
		Studio:        web.Studio(),
		AllowedOrigin: cfg.AllowedOrigin,
		TrustProxy:    cfg.TrustProxy,
		SyncEvery:     cfg.SyncInterval,
		Log:           log,
	})
	if err != nil {
		log.Error("static files", "err", err)
		os.Exit(1)
	}

	srv := &http.Server{
		Addr:              cfg.Addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       2 * time.Minute, // file attachments for Claude can be ~25 MB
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
