# 0003 — Technology stack and dependencies

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer chose the stack and approved this list of dependencies directly on 2026-12-26, without a decision issue.
- Added on 2026-12-27, and approved by the maintainer directly on the same day, without a decision issue: the two modules that came with an update of OpenTelemetry.
- Changed by [ADR 0009](0009-docker-compose.md) on 2026-12-27: the official parser of Compose files is a new dependency of the backend.

## Context

`AGENTS.md` left the technology stack pending. The maintainer chose it and added a rule: the fewer third-party dependencies, the better.

The panel has the power of root on the server ([ADR 0006](0006-security-model.md)), so each dependency is code that somebody else can change inside a privileged program.

## Options

**Docker**

- **The official SDK of Docker for Go.** The Docker project maintains it, and it covers the whole API. It brings about twenty modules into the binary, among them OpenTelemetry.
- **A client of the project, with the standard library.** The API of Docker is HTTP and JSON over a socket. No dependencies, but more code to maintain.

**SQLite driver**

- **`mattn/go-sqlite3`.** The original SQLite, in C. One module without dependencies. It needs a C compiler to build.
- **`ncruces/go-sqlite3`.** SQLite compiled to WebAssembly. No C compiler, and about six modules.
- **`modernc.org/sqlite`.** SQLite translated to Go. No C compiler, and about eleven modules.

**API and migrations**

- **oapi-codegen and goose.** Known tools, with their own dependencies.
- **Code of the project.** Handlers with `net/http`, and a small program that applies versioned SQL files.

**Interface**

- **A library for each need.** A router, a cache of requests, a translation library, a chart library and a kit of components. Less code to write, and hundreds of packages to install.
- **Code of the project.** Those parts are small for this panel, and the browser already offers dialogs, popovers and the formatting of numbers and dates.

## Decision

**Stack, chosen by the maintainer**

| Part | Technology |
|---|---|
| Backend | Go |
| Interface | React, TypeScript, Tailwind CSS and Vite |
| Database | SQLite |
| API | REST, documented with OpenAPI |
| Docker | The official Docker Engine SDK for Go |
| Interface in the binary | `go:embed` |
| License | Apache 2.0 |
| Languages | English and Spanish |

**Rule for dependencies**

A dependency is accepted only when the standard library does not cover the need, and writing it in the project would be riskier than importing it. Each one is listed here with its reason. A new one needs maintainer approval and a new ADR that changes this list.

**Backend**

| Dependency | Reason |
|---|---|
| `github.com/moby/moby/client` | The official SDK of Docker. The maintainer kept it, knowing the modules that it brings. |
| `github.com/mattn/go-sqlite3` | Go has no SQLite driver. This one is a single module without dependencies. |
| `golang.org/x/crypto` | Argon2id for the passwords, which the standard library does not have. The Go team maintains it. |
| `github.com/coder/websocket` | WebSocket for the terminal, which the standard library does not have. A single module without dependencies. |
| `github.com/compose-spec/compose-go/v2` | The official parser of Compose files, from v0.2.0 on. It brings eight more modules ([ADR 0009](0009-docker-compose.md)). |

Everything else uses the standard library: the HTTP server and its routes, JSON, TLS, the encryption of secrets, the logs, the migrations and the code that produces the API contract ([ADR 0005](0005-rest-api-contract.md)).

**Interface**

| Dependency | Reason |
|---|---|
| `react`, `react-dom` | The stack. |
| `@xterm/xterm` | The terminal emulator of the interactive terminal. Writing one in the project is not reasonable. |
| `typescript`, `vite`, `@vitejs/plugin-react` | The stack. They only run during the build. |
| `tailwindcss`, `@tailwindcss/vite` | The stack. They only run during the build. |
| `@types/react`, `@types/react-dom`, `@types/node` | Types for the type check. |
| `@playwright/test` | The end-to-end tests ([ADR 0008](0008-testing-strategy-and-ci.md)). It is not part of the product. |

The project writes the rest: the router, the requests to the API, the translations, the charts, the components and the icons. Dialogs and menus use the `dialog` element and the popovers of the browser. The unit tests of the interface use the test runner of Node.js.

The interface loads no fonts, icons or files from other servers. The panel works without internet access.

**Tools and versions**

- Go 1.27. Node.js 24, the version that CI uses in the other repositories of the organization. React 19, Vite 8 and TypeScript 7, the versions that Apps uses on this date.
- npm, with its lock file.
- The scan of known vulnerabilities uses `govulncheck`, of the Go team. It is not part of the product.
- The image is built from the official `golang` and `node` images, and ends in an empty image ([ADR 0007](0007-distribution-as-a-container.md)).
- Building the binary needs a C compiler, because of the SQLite driver. The `Dockerfile` has it, so building the image only needs Docker.

## Consequences

- The project maintains code that libraries would provide, mostly in the interface. It is more work at the beginning, and fewer updates later.
- The Docker SDK is most of the third-party code in the binary. Dependabot and the scan of known vulnerabilities watch it.
- An update can bring modules that nobody chose. The version of OpenTelemetry that fixes the vulnerabilities GO-2026-6974 and GO-2026-6975 added two to the binary: `github.com/cespare/xxhash/v2` and `go.opentelemetry.io/otel/log`.
- The binary cannot be compiled for another system from a computer without a C compiler for that system. The image is always built inside Docker, so releases do not depend on it.
- Dialogs and menus depend on features of the browser, so the panel needs a browser from 2024 or later.
