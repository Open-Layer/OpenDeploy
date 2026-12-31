# The commands of the project. Run "make" to list them.
#
# "make integration", "make integration-ssh", "make integration-podman", "make
# templates" and "make e2e" read these variables, for a disposable machine or a CI
# runner:
#
#   ODTEST_DOCKER_HOST   the Docker that the tests use. Without it, the last one
#                        skips the tests that need Docker, and the others use
#                        the local socket.
#   ODTEST_ALLOW_PRUNE   "1" runs also the tests of prune, which delete every
#                        unused resource of that Docker.
#   ODTEST_ALLOW_HOST    "1" runs also the test of the terminal of the server,
#                        which opens a shell of root on the machine of that Docker.
#
# "make integration" starts a server of Git, and one of S3, on a port of that
# machine, and reaches them at 127.0.0.1: ODTEST_SERVER_PORT, or 19822. apps/web/playwright.config.ts has
# more variables, for the end-to-end tests.

VERSION ?= dev
IMAGE ?= opendeploy:local
GO := go -C apps/server
GO_FILES := apps/server
WEB := apps/web

.DEFAULT_GOAL := help

.PHONY: help
help: ## List the commands
	@awk 'BEGIN {FS = ":.*## "} /^[a-z0-9-]+:.*## / {printf "  %-20s %s\n", $$1, $$2}' $(MAKEFILE_LIST)

.PHONY: generate
generate: ## Write the API contract and the TypeScript types from the declarations
	$(GO) run ./internal/tools/apigen

.PHONY: notices
notices: $(WEB)/node_modules ## Write the licenses of the third-party software in the image
	$(GO) run ./internal/tools/notices

$(WEB)/node_modules: $(WEB)/package.json $(WEB)/package-lock.json
	cd $(WEB) && npm ci --no-audit --no-fund
	@touch $(WEB)/node_modules

.PHONY: web
web: $(WEB)/node_modules ## Build the interface into the directory that the binary embeds
	cd $(WEB) && npm run build

.PHONY: build
build: web ## Build the binary, with the interface, in bin/
	$(GO) build -trimpath -ldflags "-X github.com/Open-Layer/OpenDeploy/apps/server/internal/version.Version=$(VERSION)" -o ../../bin/opendeploy ./cmd/opendeploy

.PHONY: fmt
fmt: ## Format the Go code
	gofmt -w $(GO_FILES)

.PHONY: test
test: $(WEB)/node_modules ## Run the unit tests
	$(GO) test -race ./...
	cd $(WEB) && npm test

.PHONY: check
check: $(WEB)/node_modules ## Run everything that CI runs without Docker
	@test -z "$$(gofmt -l $(GO_FILES))" || { echo "these files need gofmt:"; gofmt -l $(GO_FILES); exit 1; }
	$(GO) vet ./...
	$(GO) test -race ./...
	cd $(WEB) && npm run check
	cd $(WEB) && npm test
	cd $(WEB) && npm run build
	$(GO) build ./...

.PHONY: integration
integration: ## Run the tests that need a real Docker, on a disposable machine
	# Building without a Dockerfile downloads what each builder needs.
	$(GO) test -race -count=1 -timeout 20m -tags integration -run Integration ./internal/docker/ ./internal/compose/ ./internal/stacks/ ./internal/remote/ ./internal/repositories/ ./internal/monitor/
	# There is one proxy on each server, and the tests of the first line use it.
	$(GO) test -race -count=1 -tags integration -run Integration ./internal/proxy/
	# Its server of S3 uses the port of the server of Git, and the two build the same image.
	$(GO) test -race -count=1 -tags integration -run Integration ./internal/backups/ ./internal/files/

.PHONY: integration-ssh
integration-ssh: ## Run the same tests as if that Docker were the one of another server, through SSH
	ODTEST_THROUGH_SSH=1 $(MAKE) integration

.PHONY: integration-podman
integration-podman: ## Run them against Podman, which they start in that Docker: with root, and then without it
	ODTEST_ENGINE=podman $(MAKE) integration
	ODTEST_ENGINE=podman-rootless $(GO) test -race -count=1 -timeout 20m -tags integration -run Integration ./internal/docker/ ./internal/compose/ ./internal/stacks/ ./internal/monitor/

.PHONY: templates
templates: ## Install every template of the catalog on a disposable machine (3 GB of downloads)
	ODTEST_TEMPLATES=1 $(GO) test -count=1 -parallel 4 -timeout 30m -tags integration -run IntegrationTemplates -v ./internal/catalog/

.PHONY: e2e
e2e: build ## Run the end-to-end tests in a browser, against a panel started for them
	cd $(WEB) && npx playwright test

.PHONY: shots
shots: build ## Take the images of the website, on a disposable machine
	cd $(WEB) && ODTEST_SHOTS=1 npx playwright test --project=website

.PHONY: website
website: $(WEB)/node_modules ## Check the website, and write it in apps/website/dist
	cd apps/website && npm run check && npm test && npm run build

.PHONY: install-test
install-test: ## Test the script that installs the panel, on servers that it starts in a disposable machine
	# The button of the panel only goes from a version to another one.
	$(MAKE) image VERSION=98.0.0 IMAGE=opendeploy-test:98.0.0
	$(MAKE) image VERSION=98.1.0 IMAGE=opendeploy-test:98.1.0
	deploy/test-install.sh opendeploy-test 98.0.0 98.1.0

.PHONY: audit
audit: $(WEB)/node_modules ## Look for known vulnerabilities in the dependencies
	$(GO) run golang.org/x/vuln/cmd/govulncheck@v1.11.0 ./...
	cd $(WEB) && npm audit

.PHONY: image
image: ## Build the Docker image
	docker build --build-arg VERSION=$(VERSION) --file deploy/Dockerfile --tag $(IMAGE) .

.PHONY: dev-api
dev-api: ## Run the binary for development: plain HTTP on the local address
	OPENDEPLOY_TLS=off OPENDEPLOY_LISTEN=127.0.0.1:9700 OPENDEPLOY_DATA_DIR=$(CURDIR)/.local/data OPENDEPLOY_LOG_FORMAT=text $(GO) run ./cmd/opendeploy

.PHONY: dev-web
dev-web: $(WEB)/node_modules ## Run the interface for development, on http://localhost:5173
	cd $(WEB) && npm run dev

.PHONY: clean
clean: ## Delete what the builds wrote
	rm -rf bin
	find apps/server/internal/webui/dist -mindepth 1 ! -name .gitkeep -delete
