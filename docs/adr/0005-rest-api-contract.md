# 0005 — REST API contract

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue. The maintainer asked to replace the third-party code generator and to use as few dependencies as possible.
- Completed by: [ADR 0018](0018-first-stable-version.md), which says what is stable from v1.0.0.

## Context

The maintainer requires a REST API documented with OpenAPI. The interface of the panel is the first client of that API, and other systems will use it later.

The description of an API drifts from the code when people maintain both by hand. The maintainer also wants as few third-party dependencies as possible ([ADR 0003](0003-technology-stack-and-dependencies.md)).

## Options

- **A third-party generator, from a contract.** The OpenAPI document is written first, and a tool such as oapi-codegen generates the code of the server. The contract and the code cannot drift, but the tool and its libraries are dependencies.
- **Documents maintained by hand.** No dependencies. Somebody has to change the OpenAPI document, the Go types and the TypeScript types together, for dozens of operations.
- **The code describes itself.** Each operation is declared once in Go, with its types, its permission and its texts. Code of the project produces the OpenAPI document and the TypeScript types from those declarations. No dependencies, and the three cannot drift.

## Decision

Each operation of the API is declared once in Go. Code of the project, which only uses the standard library, produces from those declarations:

- the routes of the server, with the validation of each request;
- `docs/openapi.json`, the contract of the API, in OpenAPI 3.1;
- the TypeScript types that the interface uses.

`docs/openapi.json` and the TypeScript types are committed. A test fails when they are not what the code produces, so a change of the API always shows in the contract, in the same pull request.

**Shape of the API**

- The base path is `/api/v1`. Requests and answers use JSON. An operation can also receive a file as its body, as [0024](0024-code-without-git.md) says.
- Errors use the problem details format (`application/problem+json`, RFC 9457) with a stable `code`, such as `container.not_found`. The interface translates the codes. The `detail` is in English.
- Each operation declares the permission that it needs ([ADR 0006](0006-security-model.md)), and the contract shows it.
- The interface authenticates with the session cookie. API keys arrive in v0.8.0.
- Logs, statistics, events and the metrics of the server are streams of server-sent events (`text/event-stream`).
- The interactive terminal is a WebSocket. OpenAPI cannot describe its messages, so the contract explains them in the text of that operation.
- The panel serves the contract at `/api/v1/openapi.json` and shows it in a page of the interface.

**Changes**

- The API can change between minor versions until v1.0.0. The changelog lists every incompatible change.
- From v1.0.0, an incompatible change needs a new base path.

## Consequences

- The project maintains the code that produces the contract and the types. It is small and has its own tests.
- The contract only describes what the declarations can express. An operation with an unusual shape needs that code to learn it first.
- The contract is in JSON, and not in YAML as in OpenSMS, because the standard library of Go reads and writes JSON and not YAML.
- Clients for other languages can be generated from `docs/openapi.json` with any OpenAPI tool.
