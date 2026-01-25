.PHONY: build build-docker run test clean help

# Binary names
CLI_BINARY=curator
DAEMON_BINARY=curatord

# Docker image name
IMAGE_NAME=curator
IMAGE_TAG=latest

# Go parameters
GOCMD=go
GOBUILD=$(GOCMD) build
GOCLEAN=$(GOCMD) clean
GOTEST=$(GOCMD) test
GOGET=$(GOCMD) get
GOMOD=$(GOCMD) mod

# Build flags
LDFLAGS=-ldflags="-s -w"

help: ## Show this help
	@grep -E '^[a-zA-Z_-]+:.*?## .*$$' $(MAKEFILE_LIST) | sort | awk 'BEGIN {FS = ":.*?## "}; {printf "\033[36m%-20s\033[0m %s\n", $$1, $$2}'

build: ## Build CLI and daemon binaries
	$(GOBUILD) $(LDFLAGS) -o bin/$(CLI_BINARY) ./cmd/curator
	$(GOBUILD) $(LDFLAGS) -o bin/$(DAEMON_BINARY) ./cmd/curatord

build-linux: ## Build for Linux (cross-compile)
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o bin/$(CLI_BINARY)-linux-amd64 ./cmd/curator
	CGO_ENABLED=0 GOOS=linux GOARCH=amd64 $(GOBUILD) $(LDFLAGS) -o bin/$(DAEMON_BINARY)-linux-amd64 ./cmd/curatord

build-docker: ## Build Docker image
	docker build -t $(IMAGE_NAME):$(IMAGE_TAG) .

run-daemon: build ## Run the daemon locally
	./bin/$(DAEMON_BINARY) --config config/curator.yaml

run-cli: build ## Run CLI status command
	./bin/$(CLI_BINARY) --config config/curator.yaml status

test: ## Run tests
	$(GOTEST) -v ./...

clean: ## Clean build artifacts
	$(GOCLEAN)
	rm -rf bin/

deps: ## Download dependencies
	$(GOMOD) download

tidy: ## Tidy go modules
	$(GOMOD) tidy

docker-up: ## Start Docker Compose stack
	docker-compose up -d

docker-down: ## Stop Docker Compose stack
	docker-compose down

docker-logs: ## View Docker Compose logs
	docker-compose logs -f

docker-ps: ## View Docker Compose status
	docker-compose ps

# Development helpers
dev: ## Run daemon with live reload (requires air)
	air -c .air.toml

lint: ## Run linter
	golangci-lint run ./...

fmt: ## Format code
	$(GOCMD) fmt ./...
