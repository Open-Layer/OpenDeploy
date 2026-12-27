# The commands of the project. Run "make" to list them.

VERSION ?= dev
IMAGE ?= opendeploy:local
GO_FILES := cmd internal

.DEFAULT_GOAL := help

.PHONY: help
help: ## List the commands
	@awk 'BEGIN {FS = ":.*## "} /^[a-z-]+:.*## / {printf "  %-12s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: generate
generate: ## Write the API contract and the TypeScript types from the declarations
	go run ./internal/tools/apigen

web/node_modules: web/package.json web/package-lock.json
	cd web && npm ci --no-audit --no-fund
	@touch web/node_modules

.PHONY: web
web: web/node_modules ## Build the interface into the directory that the binary embeds
	cd web && npm run build

.PHONY: build
build: web ## Build the binary, with the interface, in bin/
	go build -trimpath -ldflags "-X github.com/Open-Layer/OpenDeploy/internal/version.Version=$(VERSION)" -o bin/opendeploy ./cmd/opendeploy

.PHONY: fmt
fmt: ## Format the Go code
	gofmt -w $(GO_FILES)

.PHONY: test
test: web/node_modules ## Run the unit tests
	go test -race ./...
	cd web && npm test

.PHONY: check
check: web/node_modules ## Run everything that CI runs without Docker
	@test -z "$$(gofmt -l $(GO_FILES))" || { echo "these files need gofmt:"; gofmt -l $(GO_FILES); exit 1; }
	go vet ./...
	go test -race ./...
	cd web && npm run check
	cd web && npm test
	cd web && npm run build
	go build ./...

.PHONY: e2e
e2e: build ## Run the end-to-end tests in a browser, against a panel started for them
	cd web && npx playwright test

.PHONY: audit
audit: web/node_modules ## Look for known vulnerabilities in the dependencies
	go run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd web && npm audit

.PHONY: image
image: ## Build the Docker image
	docker build --build-arg VERSION=$(VERSION) --tag $(IMAGE) .

.PHONY: dev-api
dev-api: ## Run the binary for development: plain HTTP on the local address
	OPENDEPLOY_TLS=off OPENDEPLOY_LISTEN=127.0.0.1:9700 OPENDEPLOY_DATA_DIR=.local/data OPENDEPLOY_LOG_FORMAT=text go run ./cmd/opendeploy

.PHONY: dev-web
dev-web: web/node_modules ## Run the interface for development, on http://localhost:5173
	cd web && npm run dev

.PHONY: clean
clean: ## Delete what the builds wrote
	rm -rf bin
	find internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
