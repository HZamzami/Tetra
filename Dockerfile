# syntax=docker/dockerfile:1.7
#
# Targets:
#   dev   – all tooling (Go, templ, sqlc, goose, air, Tailwind, golangci-lint). Used by compose for local work.
#   build – compiles assets + a static binary.
#   prod  – minimal distroless image that runs the binary as non-root.

ARG GO_VERSION=1.27.5

# ---------------------------------------------------------------- dev
FROM golang:${GO_VERSION}-trixie AS dev

ARG TARGETARCH=amd64
ARG TEMPL_VERSION=v0.3.1118
ARG SQLC_VERSION=1.31.1
ARG GOOSE_VERSION=v3.30.1
ARG AIR_VERSION=v1.67.4
ARG TAILWIND_VERSION=v4.3.5
ARG GOLANGCI_VERSION=2.15.0

ENV GOBIN=/usr/local/bin \
    GOFLAGS=-buildvcs=false \
    GOCACHE=/go-cache \
    GOMODCACHE=/go-mod \
    GOPATH=/go-mod/gopath \
    GOLANGCI_LINT_CACHE=/go-cache/golangci \
    HOME=/tmp

RUN go install github.com/a-h/templ/cmd/templ@${TEMPL_VERSION} \
 && go install github.com/pressly/goose/v3/cmd/goose@${GOOSE_VERSION} \
 && go install github.com/air-verse/air@${AIR_VERSION} \
 && curl -fsSL "https://github.com/sqlc-dev/sqlc/releases/download/v${SQLC_VERSION}/sqlc_${SQLC_VERSION}_linux_${TARGETARCH}.tar.gz" \
      | tar -xz -C /usr/local/bin sqlc \
 && case "$TARGETARCH" in \
      arm64) tw=arm64 tw_sum=ffcd0d21dbd7c605dc12743ff0c0b47debc963c86b399674084c1c8f2c96ecad ;; \
      *)     tw=x64   tw_sum=e47695cee3f0d90623a91f3939b08bdee610eb5ad99340adff9d4145b284d6cc ;; \
    esac \
 && curl -fsSL -o /usr/local/bin/tailwindcss \
      "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-${tw}" \
 && echo "${tw_sum}  /usr/local/bin/tailwindcss" | sha256sum -c - \
 && chmod +x /usr/local/bin/tailwindcss \
 && curl -fsSL "https://github.com/golangci/golangci-lint/releases/download/v${GOLANGCI_VERSION}/golangci-lint-${GOLANGCI_VERSION}-linux-${TARGETARCH}.tar.gz" \
      | tar -xz --strip-components=1 -C /usr/local/bin "golangci-lint-${GOLANGCI_VERSION}-linux-${TARGETARCH}/golangci-lint" \
 && apt-get update && apt-get install -y --no-install-recommends sqlite3 && rm -rf /var/lib/apt/lists/* \
 && rm -rf /go-cache /go-mod \
 # Caches are named volumes; world-writable so the container can run as the host UID.
 && mkdir -p /go-cache /go-mod /data && chmod 1777 /go-cache /go-mod /data

WORKDIR /app
EXPOSE 8080
CMD ["air", "-c", ".air.toml"]

# ---------------------------------------------------------------- build
FROM dev AS build
ENV CGO_ENABLED=0
COPY go.mod go.sum ./
RUN go mod download
COPY . .
RUN templ generate \
 && tailwindcss -i web/styles/input.css -o web/static/css/app.css --minify \
 && go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server \
 && mkdir -p /out/data

# ---------------------------------------------------------------- prod
FROM gcr.io/distroless/static-debian13:nonroot AS prod
COPY --from=build /out/server /server
COPY --from=build --chown=65532:65532 /out/data /data
ENV ADDR=:8080 DB_PATH=/data/tetra.db TZ=Asia/Riyadh
VOLUME ["/data"]
EXPOSE 8080
USER nonroot:nonroot
ENTRYPOINT ["/server"]
