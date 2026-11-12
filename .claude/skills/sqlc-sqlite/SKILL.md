---
name: sqlc-sqlite
description: sqlc v1.31.1 + modernc.org/sqlite + goose v3.30.0 conventions for Tetra — sqlc.yaml, query annotations, nullable/pointer types, sqlc.slice, WithTx, goose migration format and embedded Provider, read/write pool DSNs and pragmas. Load before writing migrations, queries, or DB code.
---
# sqlc 1.31.1 / modernc sqlite / goose 3.30.0
Source: docs.sqlc.dev (sqlite tutorial, config, annotations, named params, datatypes, tx, ddl), pkg.go.dev modernc.org/sqlite, goose docs + pkg.go.dev (fetched 2026-11-12).

## sqlc.yaml
```yaml
version: "2"
sql:
  - engine: sqlite
    schema: internal/db/migrations      # goose files; down sections ignored; read lexicographically → zero-pad 0001_
    queries: internal/db/queries
    gen: { go: { package: gen, out: internal/db/gen, sql_package: database/sql, emit_json_tags: true, emit_empty_slices: true, emit_pointers_for_null_types: true, json_tags_case_style: snake } }
```
Generated code is committed (sqlc runs via `make gen` in the tools container).

## Queries
- `-- name: X :one|:many|:exec|:execrows|:execresult|:execlastid`, `?` placeholders, `RETURNING *` works (use `:one`).
- Named: `@name` / `sqlc.arg(name)`; nullable: `sqlc.narg('name')` (no @ form). Partial update: `col = coalesce(sqlc.narg('col'), col)`.
- IN: `WHERE id IN (sqlc.slice('ids'))` → `[]int64`; **errors on empty slice** — guard in Go. Incompatible with `emit_prepared_queries` (keep off).
- Not on SQLite: `:copyfrom`, `:batch*` → bulk insert = loop inside one tx (Excel import).
- Types (verify in models.go): INTEGER→int64, REAL→float64, TEXT→string, BLOB→[]byte, BOOLEAN→bool, nullable → pointers. **Store timestamps as INTEGER unix seconds** and dates/times as TEXT (`YYYY-MM-DD`, `HH:MM:SS`) to avoid modernc time-format ambiguity; convert in Go.

## Transactions
`tx, _ := writeDB.BeginTx(ctx,nil); defer tx.Rollback(); q := gen.New(writeDB).WithTx(tx); …; tx.Commit()`.

## goose
- File: `-- +goose Up` (col 0, exactly one), optional `-- +goose Down`; triggers wrapped in `-- +goose StatementBegin/End`; each file one tx.
- Embedded: `//go:embed migrations/*.sql` → `fs.Sub` → `goose.NewProvider(goose.DialectSQLite3, writeDB, fsys)` → `p.Up(ctx)`. Run on write pool at startup before serving.

## modernc DSN & pools
```go
base := "file:" + path + "?_pragma=busy_timeout(5000)&_pragma=journal_mode(WAL)&_pragma=foreign_keys(1)&_pragma=synchronous(NORMAL)&_pragma=temp_store(MEMORY)"
writeDB = sql.Open("sqlite", base+"&_txlock=immediate"); SetMaxOpenConns(1); SetMaxIdleConns(1); SetConnMaxLifetime(0)
readDB  = sql.Open("sqlite", base+"&mode=ro");          SetMaxOpenConns(max(4,NumCPU))
```
Driver name `"sqlite"`. Pragmas in DSN apply to every pooled conn (never set via Exec). Always bound pools. Don't share a `*sql.Conn` across goroutines. Pin `modernc.org/libc` to the version in modernc/sqlite's go.mod.
