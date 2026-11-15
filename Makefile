GO ?= go
ADDR ?= 127.0.0.1:8080
DB_DIR ?= ./studio-data

.PHONY: dev test test-race vet bench build test-ui recovery-demo check

dev:
	$(GO) run ./cmd/emberkv-studio -addr "$(ADDR)" -dir "$(DB_DIR)"

test:
	$(GO) test ./...

test-race:
	$(GO) test -race ./...

vet:
	$(GO) vet ./...

bench:
	$(GO) test -run '^$$' -bench . -benchtime=300ms -benchmem ./...

build:
	$(GO) build -o emberkv ./cmd/emberkv
	$(GO) build -o emberkv-studio ./cmd/emberkv-studio

# Optional frontend development checks; no Node is needed to build or run Studio.
test-ui:
	node --test scripts/frontend-test.cjs

recovery-demo:
	./scripts/recovery-demo.sh

check: vet test test-race test-ui build
