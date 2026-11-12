# syntax=docker/dockerfile:1
ARG GO_VERSION=1.27.4

# ── tools: everything needed to generate, build, test and run in dev ──
FROM golang:${GO_VERSION}-trixie AS tools
ARG TEMPL_VERSION=v0.3.1118
ARG SQLC_VERSION=v1.31.1
ARG AIR_VERSION=v1.67.4
ARG TAILWIND_VERSION=v4.3.5
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    go install github.com/a-h/templ/cmd/templ@${TEMPL_VERSION} \
 && go install github.com/sqlc-dev/sqlc/cmd/sqlc@${SQLC_VERSION} \
 && go install github.com/air-verse/air@${AIR_VERSION}
ADD --chmod=755 https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-x64 /usr/local/bin/tailwindcss
WORKDIR /src

# ── build: generate templ + css, compile a static binary ──
FROM tools AS build
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download
COPY . .
RUN templ generate \
 && tailwindcss -i web/styles/input.css -o web/static/css/app.css --minify
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /out/tetra ./cmd/tetra \
 && mkdir -p /out/data

# ── runtime ──
FROM gcr.io/distroless/static-debian13:nonroot
COPY --from=build /out/tetra /tetra
COPY --from=build --chown=65532:65532 /out/data /data
ENV ADDR=:8080 DB_PATH=/data/tetra.db TZ=Asia/Riyadh
USER nonroot:nonroot
EXPOSE 8080
VOLUME ["/data"]
ENTRYPOINT ["/tetra"]
