// Command tetra serves the Kidana operations call log.
package main

import (
	"context"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/HZamzami/tetra/internal/ai"
	"github.com/HZamzami/tetra/internal/auth"
	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/config"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/feed"
	"github.com/HZamzami/tetra/internal/places"
	"github.com/HZamzami/tetra/internal/realtime"
	"github.com/HZamzami/tetra/internal/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
	if len(os.Args) > 1 && os.Args[1] == "enrich-legacy" {
		if err := enrichLegacy(log, os.Args[2:]); err != nil {
			log.Error("enrich-legacy", "err", err)
			os.Exit(1)
		}
		return
	}
	if len(os.Args) > 2 && os.Args[1] == "backup" {
		if err := db.Backup(context.Background(), config.Load().DBPath, os.Args[2]); err != nil {
			log.Error("backup", "err", err)
			os.Exit(1)
		}
		log.Info("backup", "file", os.Args[2])
		return
	}
	if err := run(log); err != nil {
		log.Error("fatal", "err", err)
		os.Exit(1)
	}
}

func run(log *slog.Logger) error {
	cfg := config.Load()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	loc, err := time.LoadLocation("Asia/Riyadh")
	if err != nil {
		return err
	}

	d, err := db.Open(ctx, cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = d.Close() }()

	if err := directory.Seed(ctx, d, log); err != nil {
		return err
	}
	if err := auth.EnsureAdmin(ctx, d, cfg.AdminUser, cfg.AdminPassword, log); err != nil {
		return err
	}
	if err := places.Sync(ctx, d, log); err != nil {
		return err
	}
	ix := &places.Index{}
	if err := ix.Load(ctx, d.Q); err != nil {
		return err
	}
	dir := directory.New(d)
	if err := dir.Reload(ctx); err != nil {
		return err
	}

	srv := &web.Server{
		DB:             d,
		Dir:            dir,
		Auth:           auth.New(d, auth.NewStore(ctx, d, log), cfg.CookieSecure),
		Calls:          calls.NewService(d, dir, ix, loc),
		Hub:            realtime.NewHub(),
		AI:             ai.New(cfg.AIProvider, cfg.AIAPIKey),
		Log:            log,
		Loc:            loc,
		TrustedProxies: cfg.TrustedProxies,
		Feed:           feed.Handler(d.R, web.FeedPath, cfg.BIPassword, cfg.CookieSecure, log),
	}

	hs := &http.Server{
		Addr:              cfg.Addr,
		Handler:           srv.Routes(),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       30 * time.Second,
		WriteTimeout:      30 * time.Second,
		IdleTimeout:       120 * time.Second,
		ErrorLog:          slog.NewLogLogger(log.Handler(), slog.LevelError),
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	errc := make(chan error, 1)
	go func() {
		log.Info("listening", "addr", cfg.Addr, "db", cfg.DBPath)
		if err := hs.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			errc <- err
		}
	}()
	select {
	case err := <-errc:
		return err
	case <-ctx.Done():
	}
	log.Info("shutting down", "cause", context.Cause(ctx))
	shCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	return hs.Shutdown(shCtx)
}

// healthcheck probes /healthz on ADDR so distroless images need no curl.
func healthcheck() int {
	addr := os.Getenv("ADDR")
	if addr == "" {
		addr = ":8080"
	}
	if addr[0] == ':' {
		addr = "127.0.0.1" + addr
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+addr+"/healthz", nil) //nolint:gosec // ADDR is our own listen address
	if err != nil {
		return 1
	}
	resp, err := http.DefaultClient.Do(req) //nolint:gosec // ADDR is our own listen address
	if err != nil {
		return 1
	}
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
