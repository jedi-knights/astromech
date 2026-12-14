.DEFAULT_GOAL := all

.PHONY: all build test test-cover lint tidy run-example help

all: lint test ## Lint and test (default)

build: ## Build the astromech binary into ./bin
	mkdir -p bin
	go build -o bin/astromech ./cmd/astromech

test: ## Run all tests
	go test -race -count=1 ./...

test-cover: ## Run tests with a coverage profile
	go test -race -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -1

lint: ## Run golangci-lint
	golangci-lint run ./...

tidy: ## Tidy go.mod and go.sum
	go mod tidy

run-example: ## Run astromech against examples/crontab.yaml (foreground)
	go run ./cmd/astromech -config examples/crontab.yaml -http-addr :9464

help: ## List targets
	@grep -E '^[a-z-]+:.*## ' $(MAKEFILE_LIST) | awk -F':.*## ' '{printf "  %-12s %s\n", $$1, $$2}'
