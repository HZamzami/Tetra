# Everything runs in Docker — the host only needs Docker + Compose.
DEV   := docker compose -f compose.dev.yaml
TOOLS := $(DEV) run --rm -T tools

.PHONY: dev down logs gen css test vet tidy build up backup shell

dev:            ## live-reloading dev server on http://localhost:8080
	$(DEV) up --build dev

down:
	$(DEV) down

logs:
	$(DEV) logs -f dev

gen:            ## regenerate sqlc + templ code
	$(TOOLS) sh -c 'sqlc generate && templ generate'

css:
	$(TOOLS) tailwindcss -i web/styles/input.css -o web/static/css/app.css --minify

test:           ## unit tests
	$(TOOLS) sh -c 'templ generate >/dev/null && go test ./...'

vet:
	$(TOOLS) sh -c 'templ generate >/dev/null && go vet ./... && templ fmt -fail web/templates'

tidy:
	$(TOOLS) go mod tidy

shell:
	$(TOOLS) bash

build:          ## production image
	docker compose build

up:             ## production stack (app + Caddy HTTPS); needs .env with DOMAIN
	docker compose up -d --build

backup:         ## consistent SQLite snapshot into ./backups
	mkdir -p backups
	docker run --rm -v tetra_app_data:/data -v "$(CURDIR)/backups:/out" alpine:3 \
	  sh -c 'apk add -q sqlite && sqlite3 /data/tetra.db ".backup /out/tetra-$$(date -u +%Y%m%dT%H%M%SZ).db"'
