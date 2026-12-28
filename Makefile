# The commands of the project. Run "make" to list them.
#
# "make integration", "make integration-ssh", "make integration-podman", "make
# templates" and "make e2e" read two variables, for a disposable machine or a CI
# runner:
#
#   ODTEST_DOCKER_HOST   the Docker that the tests use. Without it, the last one
#                        skips the tests that need Docker, and the others use
#                        the local socket.
#   ODTEST_ALLOW_PRUNE   "1" runs also the tests of prune, which delete every
#                        unused resource of that Docker.
#
# "make integration" starts a server of Git, and one of S3, on a port of that
# machine, and reaches them at 127.0.0.1: ODTEST_SERVER_PORT, or 19822. web/playwright.config.ts has
# more variables, for the end-to-end tests.

VERSION ?= dev
IMAGE ?= opendeploy:local
GO_FILES := cmd internal

.DEFAULT_GOAL := help

.PHONY: help
help: ## List the commands
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-20s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: generate
generate: ## Write the API contract and the TypeScript types from the declarations
	go run ./internal/tools/apigen

.PHONY: notices
notices: web/node_modules ## Write the licenses of the third-party software in the image
	go run ./internal/tools/notices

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

.PHONY: integration
integration: ## Run the tests that need a real Docker, on a disposable machine
	go test -race -count=1 -tags integration -run Integration ./internal/docker/ ./internal/compose/ ./internal/stacks/ ./internal/remote/ ./internal/repositories/ ./internal/monitor/
	# There is one proxy on each server, and the tests of the first line use it.
	go test -race -count=1 -tags integration -run Integration ./internal/proxy/
	# Its server of S3 uses the port of the server of Git.
	go test -race -count=1 -tags integration -run Integration ./internal/backups/

.PHONY: integration-ssh
integration-ssh: ## Run the same tests as if that Docker were the one of another server, through SSH
	ODTEST_THROUGH_SSH=1 $(MAKE) integration

.PHONY: integration-podman
integration-podman: ## Run them against Podman, which they start in that Docker: with root, and then without it
	ODTEST_ENGINE=podman $(MAKE) integration
	ODTEST_ENGINE=podman-rootless go test -race -count=1 -tags integration -run Integration ./internal/docker/ ./internal/compose/ ./internal/stacks/ ./internal/monitor/

.PHONY: templates
templates: ## Install every template of the catalog on a disposable machine (3 GB of downloads)
	ODTEST_TEMPLATES=1 go test -count=1 -parallel 4 -timeout 30m -tags integration -run IntegrationTemplates -v ./internal/catalog/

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
