---
name: docker-deploy
description: Tetra container build and deployment — one multi-stage Dockerfile (dev/build/prod), compose.yaml (dev) and compose.prod.yaml, Justfile, shared host Caddy, SQLite backups. Load before editing Dockerfile, compose files, Justfile or .air.toml.
---
# Docker and deploy

Same layout as kidana-qa and mashaer-analytics; keep them in step (tool versions, recipe names).

- `Dockerfile` targets: `dev` (Go + templ + sqlc + goose + air + Tailwind + golangci-lint, pinned and checksum-verified), `build` (templ generate, Tailwind, `go build -trimpath`), `prod` (`gcr.io/distroless/static-debian13:nonroot`, binary at `/server`).
- No shell in prod → exec-form ENTRYPOINT; healthcheck is `/server healthcheck` (GETs `127.0.0.1:$ADDR/healthz`).
- Dev: `compose.yaml` runs the `dev` target as the host UID with the repo bind-mounted (`:z` for SELinux) and air (`.air.toml` also rebuilds templ + Tailwind). Data in `./devdata`.
- Prod: `compose.prod.yaml`, app only, `read_only: true`, publishes `127.0.0.1:8082`. HTTPS comes from the one Caddy installed on the host, shared with the other Kidana apps (README "Deploy"). SSE needs `flush_interval -1` in that Caddy block.
- Backups: `just backup` → the image's own `backup` command (VACUUM INTO + integrity check, no internet) from the `tetra-prod_app_data` volume into `./backups`. Keep the DB on local disk, never SMB/NFS.
- Commands: always via `just` (no Makefile). `just` lists them.
