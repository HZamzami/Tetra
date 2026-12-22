# Tetra — task runner. Everything runs inside Docker; no Go/Node needed on the host.
# `just` with no arguments lists the recipes.

set dotenv-load := false

export HOST_UID := `id -u`
export HOST_GID := `id -g`

dc := "docker compose"
run := dc + " run --rm --no-deps app"

default:
    @just --list

# Build the dev image and start the app (hot reload on http://localhost:8080)
up:
    {{dc}} up -d --build
    @echo "App: http://localhost:${APP_PORT:-8080}   (logs: just logs)"

# Stop the stack (data is kept in ./devdata)
down:
    {{dc}} down

# Follow app logs
logs:
    {{dc}} logs -f app

# Open a shell in the dev container
shell:
    {{run}} bash

# Regenerate templ components and sqlc queries
gen:
    {{run}} sh -c "templ generate && sqlc generate"

# Build the Tailwind stylesheet once
css:
    {{run}} tailwindcss -i web/styles/input.css -o web/static/css/app.css --minify

# Format Go and templ sources
fmt:
    {{run}} sh -c "templ fmt . && gofmt -w ./cmd ./internal"

# Run golangci-lint and check generated code is up to date
lint:
    {{run}} sh -c "templ generate && sqlc generate && golangci-lint run ./..."

# Run all tests
test *args:
    {{run}} sh -c "templ generate && tailwindcss -i web/styles/input.css -o web/static/css/app.css && go test {{ if args == '' { './...' } else { args } }}"

# Apply migrations to the dev database (the app also does this on start)
migrate:
    {{run}} sh -c 'mkdir -p devdata && goose -dir internal/db/migrations sqlite3 "$DB_PATH" up'

# Create a new SQL migration: just migration add_something
migration name:
    {{run}} goose -dir internal/db/migrations create {{name}} sql

# Rebuild the place list from Maximo "List of Locations" exports copied into ./maximo/
# (*.xls, one per مشعر) plus, optionally, the season's service requests as maximo/tickets.xlsx
places:
    {{run}} sh -c 't=""; [ -f maximo/tickets.xlsx ] && t="-tickets maximo/tickets.xlsx"; go run ./cmd/places -o internal/db/seed/places.tsv $t maximo/*.xls'

# Fill structured fields of imported legacy calls from their notes (add --apply to write)
enrich-legacy *args:
    {{run}} go run ./cmd/server enrich-legacy {{args}}

# Tidy Go modules
tidy:
    {{run}} go mod tidy

# Production stack from .env.prod (listens on 127.0.0.1:8082)
prod:
    {{dc}} -f compose.prod.yaml up -d --build

# Consistent, checked snapshot of the production database into ./backups (needs no internet)
backup:
    mkdir -p backups
    docker run --rm --network none --user 0 -v tetra-prod_app_data:/data -v "$PWD/backups:/out:z" tetra:latest \
        backup "/out/tetra-$(date -u +%Y%m%dT%H%M%SZ).db"

# Delete the dev stack AND its cache volumes
nuke:
    {{dc}} down -v
