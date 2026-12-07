# syntax=docker/dockerfile:1
#
# Multi-arch: the web and build stages run on the build machine's own
# platform and Go cross-compiles for the target, so `docker buildx build
# --platform linux/amd64,linux/arm64` needs no emulation.
#
# The ${BUILDPLATFORM:-linux/amd64} default is for Docker's legacy builder
# (used by docker-compose v1), which doesn't set BUILDPLATFORM. It only
# works on amd64 machines; anywhere else, build with BuildKit.

# Web UI (platform independent output)
FROM --platform=${BUILDPLATFORM:-linux/amd64} node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Server
FROM --platform=${BUILDPLATFORM:-linux/amd64} golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
ARG VERSION=dev
ARG TARGETOS
ARG TARGETARCH
RUN CGO_ENABLED=0 GOOS=${TARGETOS} GOARCH=${TARGETARCH} \
      go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/libretroopers-server ./cmd/libretroopers-server \
 && mkdir -p /out/data

# Runtime. Configure with LIBRETROOPERS_* environment variables, or mount a
# config.toml at /var/lib/libretroopers/config.toml. Keep
# /var/lib/libretroopers/data on a volume: it holds the database, the server
# key and backups. The image runs as uid/gid 65532 (nonroot).
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /var/lib/libretroopers
COPY --from=build /out/libretroopers-server /usr/local/bin/libretroopers-server
COPY --from=build --chown=nonroot:nonroot /out/data /var/lib/libretroopers/data
# The example ruleset, so the image runs as-is. Mount your own and set
# ruleset.path (or LIBRETROOPERS_RULESET_PATH) for a real galaxy.
COPY rulesets /var/lib/libretroopers/rulesets
VOLUME /var/lib/libretroopers/data
EXPOSE 8080
# Distroless has no shell or curl, so the binary checks itself.
HEALTHCHECK --interval=30s --timeout=5s --start-period=15s --retries=3 \
  CMD ["/usr/local/bin/libretroopers-server", "healthcheck"]
ENTRYPOINT ["/usr/local/bin/libretroopers-server"]
CMD ["serve"]
