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

	"tetra/internal/ai"
	"tetra/internal/auth"
	"tetra/internal/calls"
	"tetra/internal/config"
	"tetra/internal/db"
	"tetra/internal/directory"
	"tetra/internal/realtime"
	"tetra/internal/web"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		os.Exit(healthcheck())
	}
	log := slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: slog.LevelInfo}))
	slog.SetDefault(log)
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
	defer d.Close()

	if err := directory.Seed(ctx, d, log); err != nil {
		return err
	}
	if err := auth.EnsureAdmin(ctx, d, cfg.AdminUser, cfg.AdminPassword, log); err != nil {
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
		Calls:          calls.NewService(d, dir, loc),
		Hub:            realtime.NewHub(),
		AI:             ai.New(cfg.AIProvider, cfg.AIAPIKey),
		Log:            log,
		Loc:            loc,
		TrustedProxies: cfg.TrustedProxies,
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

func healthcheck() int {
	addr := os.Getenv("ADDR")
	if addr == "" || addr[0] == ':' {
		addr = "127.0.0.1" + addr
	}
	if addr == "127.0.0.1" {
		addr += ":8080"
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://" + addr + "/healthz")
	if err != nil {
		return 1
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return 1
	}
	return 0
}
