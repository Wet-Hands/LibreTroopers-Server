VERSION ?= $(shell git describe --tags --always --dirty 2>/dev/null || echo dev)
BIN     := bin/libretroopers-server
LDFLAGS := -s -w -X main.version=$(VERSION)

.PHONY: all build web generate test lint check run docker clean help

all: web build

## build: compile the server (embeds whatever is in web/build)
build:
	CGO_ENABLED=0 go build -trimpath -ldflags "$(LDFLAGS)" -o $(BIN) ./cmd/libretroopers-server

## web: build the SvelteKit app into web/build
web: web/node_modules
	cd web && npm run build
	touch web/build/.gitkeep

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci
	touch $@

## generate: regenerate sqlc queries and OpenAPI types (commit the result)
generate:
	go generate ./...

## test: run Go tests
test:
	go test -race ./...

## lint: Go lint and web type check
lint: web/node_modules
	golangci-lint run
	cd web && npm run check

## check: everything CI runs
check: generate lint test
	git diff --exit-code -- internal/store/db internal/api/api.gen.go

## run: build and serve with config.toml (or defaults)
run: all
	./$(BIN) serve

## docker: build the container image (libretroopers-server:latest)
docker:
	docker build --build-arg VERSION=$(VERSION) -t libretroopers-server .

clean:
	rm -rf bin web/.svelte-kit
	find web/build -mindepth 1 ! -name .gitkeep -delete

help:
	@grep -E '^## ' Makefile | sed 's/^## //'
