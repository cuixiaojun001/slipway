GO ?= go
NPM ?= npm
VERSION ?= dev

.DEFAULT_GOAL := help

.PHONY: help test test-race vet fmt-check check web dev-up cli server build tidy

help: ## List the available targets
	@awk 'BEGIN {FS = ":.*##"; printf "Usage: make \033[36m<target>\033[0m\n"} /^[a-zA-Z_-]+:.*##/ {printf "  \033[36m%-12s\033[0m %s\n", $$1, $$2}' $(MAKEFILE_LIST)

test: ## Run the Go tests
	$(GO) test ./...

test-race: ## Run the Go tests with the race detector, as CI does
	$(GO) test -race ./...

vet: ## Run go vet
	$(GO) vet ./...

fmt-check: ## Fail when a Go file is not gofmt'ed
	@out="$$(gofmt -l .)"; if [ -n "$$out" ]; then echo "not gofmt'ed:"; echo "$$out"; exit 1; fi

check: fmt-check vet test-race web ## Everything CI runs: gofmt check, vet, tests with -race, dashboard build

web: ## Install dashboard dependencies and build it into web/dist (also type-checks it)
	$(NPM) --prefix web ci --no-audit --no-fund
	$(NPM) --prefix web run build

dev-up: ## Create or refresh the local k3d environment; DOCKER_MIRROR=... uses a Docker Hub mirror
	./hack/dev/up.sh

cli: ## Build bin/slipway
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -ldflags "-X main.version=$(VERSION)" -o bin/slipway ./cmd/cli

server: ## Build bin/server; run `make web` first to embed the latest dashboard
	mkdir -p bin
	CGO_ENABLED=0 $(GO) build -trimpath -o bin/server ./cmd/server

build: ## Compile every package without writing binaries
	$(GO) build ./...

tidy: ## Tidy go.mod and go.sum
	$(GO) mod tidy
