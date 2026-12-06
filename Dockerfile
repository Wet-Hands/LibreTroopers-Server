# Web UI
FROM node:22-alpine AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN npm ci
COPY web/ ./
RUN npm run build

# Server
FROM golang:1.26 AS build
WORKDIR /src
COPY go.mod go.sum ./
RUN go mod download
COPY . .
COPY --from=web /src/web/build ./web/build
ARG VERSION=dev
RUN CGO_ENABLED=0 go build -trimpath -ldflags "-s -w -X main.version=${VERSION}" \
      -o /out/libretroopers-server ./cmd/libretroopers-server \
 && mkdir -p /out/data

# Runtime: mount config.toml at /var/lib/libretroopers/config.toml and
# keep /var/lib/libretroopers/data on a volume (it holds the server key).
FROM gcr.io/distroless/static-debian12:nonroot
WORKDIR /var/lib/libretroopers
COPY --from=build /out/libretroopers-server /usr/local/bin/libretroopers-server
COPY --from=build --chown=nonroot:nonroot /out/data /var/lib/libretroopers/data
# The example ruleset, so the image runs as-is. Mount your own and set
# ruleset.path (or LIBRETROOPERS_RULESET_PATH) for a real galaxy.
COPY rulesets /var/lib/libretroopers/rulesets
VOLUME /var/lib/libretroopers/data
EXPOSE 8080
ENTRYPOINT ["/usr/local/bin/libretroopers-server"]
CMD ["serve"]
