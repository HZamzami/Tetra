---
name: go-web
description: Tetra's Go 1.27 + chi v5.5.0 + net/http conventions — router/middleware stack, auth groups, sessions (scs + custom SQLite store), CSRF via http.CrossOriginProtection, SSE, embedded static files, graceful shutdown, slog, tests. Load before touching cmd/ or internal/web, internal/auth, internal/realtime.
---
# Go web layer (Go 1.27.4, chi v5.5.0, scs v2.9.0)
Source: pkg.go.dev chi v5.5.0 + middleware, net/http go1.27.4, go1.25–1.27 release notes, scs README (fetched 2026-11-12).

## Router & middleware
- chi v5.5.0 calls `r.SetPathValue` for URL params, so `r.PathValue("id")` == `chi.URLParam(r,"id")`. Prefer `r.PathValue`. Not visible in top-level `r.Use` middleware (pre-routing); visible in `Group`/`With` middleware.
- `Use` panics after routes are defined. `Group` copies the parent stack.
- **RealIP is deprecated (spoofable).** Behind Caddy use exactly one: `middleware.ClientIPFromXFF(<trusted proxy CIDRs>)`; read with `middleware.GetClientIP(ctx)`. In compose Caddy is not 127.0.0.1 — trust the docker network CIDR (config `TRUSTED_PROXIES`).
- Stack order: `RequestID` → `ClientIPFromXFF` → slog request logger (wrap with `middleware.NewWrapResponseWriter`) → `Recoverer` → `CleanPath` → `StripSlashes` → `http.NewCrossOriginProtection().Handler` → `sm.LoadAndSave` → `Heartbeat("/healthz")`.
- No `middleware.Compress` (Caddy encodes). `middleware.Timeout` only on non-SSE groups.
- Auth: `RequireUser` (no user → htmx: `HX-Redirect: /login` with 200; else 303) and `RequireAdmin` as Group middleware. Set `Cache-Control: no-store` on authed pages. Send `Vary: HX-Request` when fragment-vs-page depends on it.

## CSRF
Use `http.CrossOriginProtection` (Go 1.25+, Fetch-metadata/Origin based, no tokens). Requirements: never mutate on GET; session cookie `SameSite=Lax`, `Secure` in prod, `HttpOnly`. `AddTrustedOrigin` the public origin only if a proxy rewrites Host. Test: POST with `Sec-Fetch-Site: cross-site` → 403.

## Sessions (scs)
- No pure-Go SQLite store upstream (sqlite3store needs mattn/cgo) → **custom store** in internal/auth implementing `Find/Commit/Delete` (+ ctx variants), table `sessions(token TEXT PK, data BLOB NOT NULL, expiry INTEGER NOT NULL)` unix seconds, cleanup goroutine every 5 min.
- Login: `sm.RenewToken(ctx)` then `sm.Put(ctx,"userID",id)`. Logout: `sm.Destroy`. Custom types need `gob.Register`.
- scs's writer does not implement Flusher → use `http.NewResponseController(w)`.

## SSE
```go
rc := http.NewResponseController(w); _ = rc.SetWriteDeadline(time.Time{})
h := w.Header(); h.Set("Content-Type","text/event-stream"); h.Set("Cache-Control","no-cache"); h.Set("X-Accel-Buffering","no")
// loop: select ctx.Done / 25s ": ping\n\n" / hub msg "event: X\ndata: ...\n\n"; rc.Flush() each time
```
`Server.BaseContext` returns the signal ctx so streams end on shutdown.

## Static files
`//go:embed` (dirs skip `.`/`_` files unless `all:`), `fs.Sub`, `http.FileServerFS`. Embedded files have zero modtime → use a content-hash query (`/static/app.css?v=<hash>`) + `Cache-Control: public, max-age=31536000, immutable`.

## Server
Timeouts: ReadHeader 5s, Read 15s, Write 30s (SSE clears it), Idle 120s. `signal.NotifyContext(SIGINT,SIGTERM)`, `srv.Shutdown(10s ctx)`. `ErrorLog: slog.NewLogLogger(h, slog.LevelError)`. JSON slog to stdout.

## Tests
Table-driven through the real router with `httptest`; `req.SetPathValue` for isolated handlers; Go 1.27 has `httptest.NewTestServer` + `testing/synctest` for time-based code; benchmarks use `for b.Loop()`.
