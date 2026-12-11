// Package db opens the SQLite pools, runs embedded migrations and exposes sqlc queries.
package db

import (
	"context"
	"database/sql"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"runtime"

	"github.com/pressly/goose/v3"
	_ "modernc.org/sqlite"

	"github.com/HZamzami/tetra/internal/db/gen"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

//go:embed seed/*.tsv
var SeedFS embed.FS

// DB holds a single-connection writer pool and a read-only reader pool.
type DB struct {
	W, R *sql.DB
	Q    *gen.Queries // writes (and reads that must see the latest write)
	RQ   *gen.Queries // reads
}

func Open(ctx context.Context, path string) (*DB, error) {
	base := "file:" + path +
		"?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)" +
		"&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"

	w, err := sql.Open("sqlite", base+"&_txlock=immediate")
	if err != nil {
		return nil, err
	}
	w.SetMaxOpenConns(1)
	w.SetMaxIdleConns(1)
	w.SetConnMaxLifetime(0)
	if err := w.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("open db: %w", err)
	}
	if err := migrate(ctx, w); err != nil {
		return nil, fmt.Errorf("migrate: %w", err)
	}

	r, err := sql.Open("sqlite", base+"&mode=ro")
	if err != nil {
		return nil, err
	}
	n := max(4, runtime.NumCPU())
	r.SetMaxOpenConns(n)
	r.SetMaxIdleConns(n)

	return &DB{W: w, R: r, Q: gen.New(w), RQ: gen.New(r)}, nil
}

func (d *DB) Close() error {
	return errors.Join(d.R.Close(), d.W.Close())
}

// Tx runs fn inside an IMMEDIATE write transaction.
func (d *DB) Tx(ctx context.Context, fn func(q *gen.Queries) error) error {
	tx, err := d.W.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if err := fn(d.Q.WithTx(tx)); err != nil {
		return err
	}
	return tx.Commit()
}

func migrate(ctx context.Context, w *sql.DB) error {
	fsys, err := fs.Sub(migrationsFS, "migrations")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, w, fsys)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}
