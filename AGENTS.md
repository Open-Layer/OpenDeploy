# OpenDeploy — Agent Instructions

## Organization Standards

Read and follow:

- https://github.com/Open-Layer/.github/blob/main/AGENTS.md
- https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md

Report any inability to access these documents.

## Project Overview

OpenDeploy is a self-hosted web panel that manages
Docker on a server. It grows, version by version, into
a complete platform to deploy applications.

## Approved Scope

v0.1.0 is the complete administration of Docker:

- Dashboard with the resources of the server.
- Containers, images, volumes, networks and registries.
- Logs, statistics, events and an interactive terminal
  in real time.
- Prune and information about Docker Engine.
- Native authentication, users, and roles and
  permissions (RBAC).
- English and Spanish, and light and dark themes.
- REST API documented with OpenAPI.

Later versions add Docker Compose, an application
catalog, several servers, deployments from Git, a
reverse proxy with domains and certificates, backups,
monitoring and Podman.

See docs/adr/0001-product-scope-and-roadmap.md for the
scope of each version, and docs/ROADMAP.md for what is
done. Update docs/ROADMAP.md in the same change that
completes a feature.

## Project-Specific Requirements

- Follow the principle of least privilege.
- Protect deployment credentials and secrets.
- Prevent unauthorized command execution.
- Never access production infrastructure without
  explicit authorization.
- Consider deployment rollback and recovery.
- Protect access to Docker sockets and host resources.
- Maintain isolation between applications.
- Use as few third-party dependencies as possible.
  Prefer the standard library and code of the project.
  A new dependency needs maintainer approval and its
  reason in an ADR. See
  docs/adr/0003-technology-stack-and-dependencies.md.
- The backend never runs a shell or an external
  program. It reaches Docker only through the official
  SDK.
- Every operation of the API declares its permission.
  The server enforces the roles, not the interface. See
  docs/adr/0006-security-model.md.
- Never log passwords, tokens, cookies or the values of
  environment variables.
- docs/openapi.json is the contract of the API. The
  code produces it, and a test compares them. See
  docs/adr/0005-rest-api-contract.md.
- Every text of the interface exists in English and in
  Spanish. The texts are in web/src/locales, and a test
  compares the two languages.
- The interface never shows an error of the API as it
  comes. It translates the code of the error.
- Tests that use a real Docker run only on a disposable
  machine or on a CI runner. See
  docs/adr/0008-testing-strategy-and-ci.md.
- Do not copy code or resources from other projects.
  See docs/adr/0002-license-and-reference-policy.md.

## Architecture

One Go binary serves the REST API and the interface,
which is embedded in it, and stores its data in SQLite.
The interface uses React, TypeScript, Tailwind CSS and
Vite. OpenDeploy is distributed as a Docker image that
mounts the Docker socket of the host.

The Go module is at the root. The binary is in
cmd/opendeploy, the backend in internal and the
interface in web. See
docs/adr/0004-architecture-and-repository-layout.md
for the layout, and
docs/adr/0007-distribution-as-a-container.md for the
image.

Before opening a pull request, run `make check` and
`make e2e`. They need Go 1.27, a C compiler and Node.js
24 or later, and the second one needs the browser of
Playwright: `npx playwright install chromium` in web.
After changing the operations of the API in
internal/api, run `make generate`.

`make integration` runs the tests that need a real
Docker. It needs ODTEST_DOCKER_HOST, and only runs on a
disposable machine. With the same variable, `make e2e`
runs also the end-to-end tests that need Docker. The
Makefile explains both.

`make dev-api` and `make dev-web` run the panel for
development. `make image` builds the Docker image, and
deploy/README.md explains how to run it.

Read docs/adr/README.md before changing code. Record new
decisions there.

## Current Status

The decisions for v0.1.0 are approved and recorded. The
binary serves the embedded interface over HTTPS, and
the image runs it. The panel has its first-run setup,
login, sessions, users and the three roles, the
dashboard and the section of the system. It does not
manage containers, images, volumes, networks or
registries yet. docs/ROADMAP.md says what is done. No
release exists yet.

Do not implement unapproved decisions.
