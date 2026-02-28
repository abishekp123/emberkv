GO ?= go
NPM ?= npm
ADDR ?= 127.0.0.1:8080
DB_DIR ?= ./studio-data

.PHONY: dev dev-ui frontend-install frontend-build test test-race vet bench build build-go test-ui test-e2e recovery-demo check

# Compiled frontend assets are checked in. Normal startup requires only Go.
dev:
	$(GO) run ./cmd/emberkv-studio -addr "$(ADDR)" -dir "$(DB_DIR)"

# Run make dev in another terminal; Vite proxies /api to localhost:8080.
dev-ui:
	$(NPM) --prefix frontend run dev

frontend-install:
	$(NPM) --prefix frontend ci

frontend-build:
	$(NPM) --prefix frontend run build

build: frontend-build build-go

build-go:
	$(GO) build -o emberkv ./cmd/emberkv
	$(GO) build -o emberkv-studio ./cmd/emberkv-studio

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

bench:
	$(GO) test -run '^$$' -bench . -benchtime=300ms -benchmem ./...

test-ui:
	$(NPM) --prefix frontend run typecheck
	$(NPM) --prefix frontend test

test-e2e: frontend-build
	$(NPM) --prefix frontend run test:e2e

recovery-demo:
	./scripts/recovery-demo.sh

check: vet test test-race test-ui build
