---
name: docker-azure-deploy
description: Tetra container build and Azure VM deployment — multi-stage Dockerfile (templ + Tailwind standalone + CGO-free Go on distroless nonroot), compose prod (app + Caddy) and dev/tools, Caddyfile for SSE, az CLI VM setup, SQLite backup to Blob, SQLite-in-Docker pitfalls. Load before editing Dockerfile, compose files, Caddyfile, Makefile, or deploy/.
---
# Docker + Caddy + Azure VM
Source: docs.docker.com (cache mounts, golang guide, compose services, file watch), distroless README, caddyserver.com (reverse_proxy, running, automatic-https), Docker Hub golang/caddy tags, Microsoft Learn VM + blob upload (fetched 2026-11-12). Items marked (verify) were not confirmed on a fetched page.

## Images (pinned)
- Build: `golang:1.27.4-trixie` (alpine is "not officially supported" by Go). Tailwind: `ADD --chmod=755 https://github.com/tailwindlabs/tailwindcss/releases/download/v4.3.5/tailwindcss-linux-x64 /usr/local/bin/tailwindcss` (verify asset name on first build).
- templ: `go install github.com/a-h/templ/cmd/templ@v0.3.1118`; sqlc in tools image: `sqlc/sqlc:1.31.1` (verify tag) or `go install github.com/sqlc-dev/sqlc/cmd/sqlc@v1.31.1`.
- Runtime: `gcr.io/distroless/static-debian13:nonroot` (debian12 tags deprecated). No shell → exec-form ENTRYPOINT, healthcheck built into the binary (`/tetra healthcheck` GETs `127.0.0.1:8080/healthz`). Nonroot uid 65532 (verify).
- Proxy: `caddy:2.11.9-alpine`.

## Dockerfile rules
BuildKit cache mounts `/go/pkg/mod` and `/root/.cache/go-build`; copy go.mod/go.sum first; `templ generate && tailwindcss … --minify` before `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"`. Create `/data` in build stage and `COPY --chown=65532:65532` it so new named volumes inherit ownership.

## Compose
- Prod `compose.yaml`: app (`expose: 8080`, volume `app_data:/data`, `read_only: true`, healthcheck `["CMD","/tetra","healthcheck"]`, `restart: unless-stopped`, `env_file: [{path: .env, required: false}]`) + caddy (ports 80, 443, 443/udp; mount `./deploy/caddy:/etc/caddy` directory not file; volumes caddy_data (must persist), caddy_config; `depends_on: {app: {condition: service_healthy}}`).
- Dev: `compose.dev.yaml` with a `dev` target from golang image running `templ generate --watch --proxy` + `tailwindcss --watch --poll` + air against a bind mount (compose `watch` sync can't target distroless).
- Tools service for `go test`, `sqlc generate`, `go mod tidy` so the host needs only Docker.

## Caddyfile
```
{$DOMAIN} {
  encode zstd gzip
  header { Strict-Transport-Security "max-age=31536000; includeSubDomains"; X-Content-Type-Options nosniff; X-Frame-Options DENY; Referrer-Policy strict-origin-when-cross-origin; -Server }
  reverse_proxy app:8080 { flush_interval -1 }
}
```
SSE flushes immediately with `text/event-stream` anyway; `-1` is belt-and-braces. If compression buffers SSE, exclude `/events` from `encode`. Local test: `tls internal`.

## Azure VM (verify flags against `az vm create --help`)
```
az group create -n tetra-rg -l <region>
az vm create -g tetra-rg -n tetra-vm --image Ubuntu2404 --size Standard_B2s --admin-username azureuser --generate-ssh-keys --public-ip-sku Standard --public-ip-address-dns-name <label> --assign-identity
az vm open-port -g tetra-rg -n tetra-vm --port 80,443 --priority 900
ssh … 'curl -fsSL https://get.docker.com | sudo sh && sudo usermod -aG docker $USER'
```
FQDN `<label>.<region>.cloudapp.azure.com`; Caddy needs DNS + 80/443 open; use LE staging while testing.

## Backups
Host cron: `docker run --rm -v tetra_app_data:/data -v /var/backups/tetra:/out alpine:3 sh -c "apk add -q sqlite && sqlite3 /data/tetra.db \".backup '/out/tetra-$TS.db'\""` → gzip → `az login --identity` → `az storage blob upload --auth-mode login -c sqlite -n … -f … --tier Cool`. VM identity needs "Storage Blob Data Contributor". Keep 7 local days.

## SQLite-in-Docker pitfalls
Local disk only (never Azure Files/SMB/NFS); mount the directory (WAL/SHM siblings); never `cp` a live DB; bind mounts need `chown 65532:65532`; `temp_store=MEMORY` with read_only rootfs; single replica; SIGTERM shutdown so WAL checkpoints.
