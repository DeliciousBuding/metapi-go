# syntax=docker/dockerfile:1
#
# Multi-stage build for metapi-go.
# BuildKit cache mounts speed up CI by persisting the Go module/build caches
# and the Bun install cache across builds. Requires DOCKER_BUILDKIT=1 (default
# on Docker Engine 23+ and Docker Desktop).

# ARG declared before the first FROM is visible to every stage.
ARG VERSION=dev
# Build provenance surfaced by GET /api/about. No default: a plain
# `docker build` produces an empty commit/build time, which the About page
# renders as an em-dash instead of a fabricated SHA/timestamp. CI passes the
# real values (see .github/workflows/main.yml docker-push).
ARG COMMIT
ARG BUILD_TIME
# Single source of truth: .github/workflows/main.yml env.BUN_VERSION
# (docker-push/docker-build pass BUN_VERSION + BUN_DIGEST as build-args; the
# defaults below match). scripts/bun_install_wiring_test.go enforces the match.
ARG BUN_VERSION=1.4.4
ARG BUN_DIGEST=sha256:4cf82f5686b196504fe119db3fcd9185b191f82ece82c40680e597228ec6070a

# Stage 1: Frontend build (Bun + Rsbuild)
FROM oven/bun:${BUN_VERSION}-alpine@${BUN_DIGEST} AS web
WORKDIR /app/web
COPY web/package.json web/bun.lock ./
# The install retry policy is shared with CI so the two cannot drift. It lives in
# scripts/ rather than in a composite action because .dockerignore excludes
# .github from the build context.
COPY scripts/bun-install.sh /tmp/bun-install.sh
# The cache mount target is bun's real install cache. It used to point at
# /root/.bun/install-cache (hyphen) while bun reads and writes
# /root/.bun/install/cache (slash) -- confirmed with `bun pm cache` -- so the
# mount cached nothing at all and the comment above it was false: every image
# build re-downloaded every tarball from scratch. That is also what made this
# step the one most exposed to the registry/CDN integrity faults the shared
# retry script exists to absorb.
RUN --mount=type=cache,target=/root/.bun/install/cache \
    sh /tmp/bun-install.sh
COPY web ./
RUN bun run build:web

# Stage 2: Go build
FROM golang:1.27.5-alpine3.24@sha256:73ccbb50bd7aee45389a12248d61e76f144a841429551fd6208201b535b09868 AS build
ARG VERSION
ARG COMMIT
ARG BUILD_TIME
WORKDIR /app
COPY go.mod go.sum ./
# Module cache mount: `go mod download` becomes a no-op when go.sum hasn't
# changed, because every module is already in /go/pkg/mod.
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download
# Narrow COPY: only the Go source the binary needs. web/src, web/node_modules,
# web/package.json etc. are never compiled by the Go toolchain and would only
# bust the build cache when the frontend changes. web/dist arrives from the
# frontend stage below.
COPY cmd/ ./cmd/
COPY internal/ ./internal/
COPY store/ ./store/
COPY handler/ ./handler/
COPY router/ ./router/
COPY auth/ ./auth/
COPY config/ ./config/
COPY service/ ./service/
COPY platform/ ./platform/
COPY proxy/ ./proxy/
COPY routing/ ./routing/
COPY scheduler/ ./scheduler/
COPY app/ ./app/
COPY transform/ ./transform/
COPY e2e/ ./e2e/
COPY web/embed.go ./web/embed.go
COPY --from=web /app/web/dist ./web/dist
# Build cache mount: incremental Go compilation state survives across builds,
# so unchanged packages aren't recompiled even when the source context shifts.
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X github.com/deliciousbuding/metapi-go/internal/version.Version=${VERSION} -X github.com/deliciousbuding/metapi-go/internal/version.Commit=${COMMIT} -X github.com/deliciousbuding/metapi-go/internal/version.BuildTime=${BUILD_TIME}" \
    -o metapi ./cmd/server
RUN --mount=type=cache,target=/root/.cache/go-build \
    --mount=type=cache,target=/go/pkg/mod \
    CGO_ENABLED=0 go build -trimpath -buildvcs=false \
    -ldflags="-s -w -X github.com/deliciousbuding/metapi-go/internal/version.Version=${VERSION} -X github.com/deliciousbuding/metapi-go/internal/version.Commit=${COMMIT} -X github.com/deliciousbuding/metapi-go/internal/version.BuildTime=${BUILD_TIME}" \
    -o metapi-migrate ./cmd/migrate

# Stage 3: Runtime
FROM alpine:3.24@sha256:be2656061b536c1883c4034790e21d0a09c5aaaf51968b89368a3c0371ea2c9a
RUN apk add --no-cache ca-certificates tzdata
RUN addgroup -g 1001 -S appgroup && adduser -u 1001 -S appuser -G appgroup
RUN mkdir -p /app/data && chown -R appuser:appgroup /app/data
COPY --from=build /app/metapi /usr/local/bin/metapi
COPY --from=build /app/metapi-migrate /usr/local/bin/metapi-migrate
COPY LICENSE THIRD_PARTY_NOTICES.md /licenses/
COPY licenses/ /licenses/licenses/
USER appuser
EXPOSE 4000
ENV HOST=0.0.0.0 \
    DATA_DIR=/app/data
VOLUME ["/app/data"]
HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
  CMD ["/usr/local/bin/metapi", "healthcheck"]
CMD ["/usr/local/bin/metapi"]
