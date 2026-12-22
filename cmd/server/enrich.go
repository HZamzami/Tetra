package main

import (
	"context"
	"flag"
	"fmt"
	"log/slog"
	"os"
	"time"

	"github.com/HZamzami/tetra/internal/calls"
	"github.com/HZamzami/tetra/internal/config"
	"github.com/HZamzami/tetra/internal/db"
	"github.com/HZamzami/tetra/internal/directory"
	"github.com/HZamzami/tetra/internal/places"
)

// enrichLegacy reads place, responders, Malik number, risk, outcome and
// agencies out of imported calls' old log text. Dry run unless -apply.
//
//	tetra enrich-legacy [-apply]
func enrichLegacy(log *slog.Logger, args []string) error {
	fs := flag.NewFlagSet("enrich-legacy", flag.ContinueOnError)
	apply := fs.Bool("apply", false, "write the changes (default: dry run, report only)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	cfg := config.Load()
	ctx := context.Background()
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
	rep, err := calls.NewService(d, dir, ix, loc).EnrichLegacy(ctx, *apply)
	if err != nil {
		return err
	}
	mode := "dry run — nothing written; add -apply to save"
	if *apply {
		mode = "applied"
	}
	_, err = fmt.Fprintf(os.Stdout, "%s\n%s", mode, rep)
	return err
}
