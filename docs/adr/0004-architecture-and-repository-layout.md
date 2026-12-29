# 0004 — Architecture and repository layout

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue. The maintainer chose to embed the interface in the binary.
- Changed by [ADR 0009](0009-docker-compose.md) on 2026-12-27: the packages `compose` and `stacks` are new.
- Changed by [ADR 0025](0025-repository-layout.md) on 2026-12-28: the folders of the applications are in `apps/`.

## Context

`AGENTS.md` left the architecture pending. v0.1.0 is a panel for one server ([ADR 0001](0001-product-scope-and-roadmap.md)), distributed as one container ([ADR 0007](0007-distribution-as-a-container.md)). Later versions add more servers and Podman, and the first version should not make them harder.

The other repositories of the organization keep each application in `apps/`. Go expects its module at the root of the repository.

## Options

**Processes**

- **One binary.** The API, the interface and the database in one process. One container to install, to update and to back up.
- **Separate services.** A server for the API, another for the interface and a database server. More parts to run and to secure, with no benefit for one server.

**Layout**

- **Go module at the root, interface in `web/`.** `go build`, `go test` and the versions of the module work without extra steps.
- **`apps/server` and `apps/web`.** The same layout as OpenSMS and Apps. The tags of a Go module in a folder need a prefix, and the binary cannot embed files from outside its module.

## Decision

**One binary**

- One Go binary, `opendeploy`, serves the REST API and the interface.
- The interface is a single-page application. Its build is embedded in the binary with `go:embed`.
- The data is in one SQLite file. Versioned SQL files, embedded in the binary, create and change its tables. The binary applies the missing ones when it starts.
- The binary needs no other service, and no file outside its data directory.

**Data directory**

`/data` holds the database, its copies, the TLS certificate and the encryption key. Nothing else has state.

**Configuration**

Environment variables that start with `OPENDEPLOY_`. Each one has a safe default.

**Backend**

The backend is split in packages by responsibility, in `internal/`:

| Package | Responsibility |
|---|---|
| `api` | Declares the operations and produces the routes, the contract and the TypeScript types ([ADR 0005](0005-rest-api-contract.md)) |
| `audit` | What an entry of the audit log can say ([ADR 0016](0016-second-factor-tokens-and-audit.md)) |
| `auth` | Passwords, sessions, second factors, access tokens and the first administrator |
| `backups` | Copies the volumes, the stacks and the panel, and restores them ([ADR 0014](0014-backups.md)) |
| `catalog` | The templates of the project and the ones of the users |
| `compose` | Reads Compose files. The only package that uses their parser |
| `config` | Configuration |
| `docker` | The only package that talks to Docker |
| `git` | Talks to GitHub, GitLab and Gitea ([ADR 0012](0012-deployments-from-git.md)) |
| `hostinfo` | Processor, memory and storage of each server |
| `monitor` | Looks at the servers each minute: the history, the health checks and the alerts ([ADR 0015](0015-monitoring-and-notifications.md)) |
| `notify` | Sends the alerts by email, Telegram and webhook |
| `outside` | Opens the connections to the addresses that people write |
| `proxy` | Installs and configures Caddy, and keeps the domains ([ADR 0013](0013-domains-and-certificates.md)) |
| `rbac` | Roles and permissions |
| `registries` | The registries of images and their credentials |
| `remote` | The connection to the other servers. The only package that uses SSH ([ADR 0011](0011-several-servers.md)) |
| `repositories` | The accounts of Git, and what each repository has |
| `s3` | Signs and sends the requests to a storage of S3 |
| `secrets` | The key of the panel, and the encryption of the stored credentials |
| `server` | HTTPS, the protective middleware, the streams and the embedded interface |
| `servers` | The servers, the key that enters them, and what each one needs to work |
| `source` | Reads the code of a commit, and gives each build only what it needs |
| `stacks` | Keeps the stacks of each server, and builds and deploys them |
| `store` | The database and its migrations |

- The rest of the code reaches Docker through an interface that `docker` implements. The tests replace it. Each server has its own ([ADR 0011](0011-several-servers.md)), and Podman uses the same one ([ADR 0017](0017-podman.md)). A check fails if another package talks to Docker.
- The permission of each operation is part of its declaration, so the access control is in one place ([ADR 0006](0006-security-model.md)).

**Real time**

- Logs, statistics, events and metrics are streams of server-sent events over the same HTTPS connection.
- The interactive terminal uses a WebSocket, because it sends and receives at the same time.

**Interface**

- React, TypeScript, Tailwind CSS and Vite, in `web/`.
- Its texts are in `web/src/locales/`, one file per language.
- During development, Vite serves the interface and forwards the requests of the API to the binary.

**Layout**

| Folder | Content |
|---|---|
| `cmd/opendeploy/` | The entry point of the binary. |
| `internal/` | The backend. |
| `web/` | The interface. |
| `docs/` | The documentation, the ADRs and the contract of the API. |
| `deploy/` | The files and the guide to run the image. |

The Go module is `github.com/Open-Layer/OpenDeploy`, at the root. The root also has the `Dockerfile` and the `Makefile`, because the tools look for them there.

## Consequences

- Installing, updating and backing up the panel is one container and one volume.
- One process serves everything, so the panel does not scale to several instances. One server does not need it.
- SQLite allows one writer at a time. The panel writes little: users, sessions, registries and settings.
- The layout differs from the other repositories of the organization.
- The interface has to be built before the binary. The `Makefile` and the `Dockerfile` do it in that order.
