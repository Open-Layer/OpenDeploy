# 0025 — The repository has the layout of the other projects

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer asked on 2026-12-28 to organize the folders as in the other projects of Open-Layer, without a decision issue. Where each file goes waits for the review of the maintainer.

## Context

[ADR 0004](0004-architecture-and-repository-layout.md) put the module of Go in the root and the interface in `web/`, and said that this was not the layout of the organization. The repository gets a website now, which is another application. OpenSMS and OpenGPS keep each application in `apps/`, and the root only has the files that GitHub, the editors and the agents look for there.

ADR 0004 had two reasons against `apps/server`:

- The tags of a Go module in a folder need a prefix. Nobody imports this module: everything is in `internal`, and the panel is distributed as an image.
- The binary cannot embed files from outside of its module. The build of the interface already writes in a folder of the module, and it does it from any place.

## Options

- **`apps/server`, `apps/web` and `apps/website`.** As in the other projects. The paths of the previous ADRs are the old ones.
- **Only the website in `apps/`.** Nothing moves, and there are two rules for where an application goes.

## Decision

| Folder | Content |
|---|---|
| `apps/server/` | The binary: `cmd/opendeploy`, `internal/`, and the module `github.com/Open-Layer/OpenDeploy/apps/server`. |
| `apps/web/` | The interface, which the binary embeds. |
| `apps/website/` | The website of the project ([ADR 0027](0027-website.md)). |
| `deploy/` | What installs the panel: the script, the `Dockerfile`, the Compose file, the unit of Podman and the guide. |
| `docs/` | The documentation, the contract of the API and the ADRs. |
| `docs/brand/` | The logo and its colors. |

- The root keeps the `Makefile`, `.dockerignore` and the licenses, because the tools and the image look for them there. Every command runs from the root, with `make`.
- `docs/openapi.json` stays in its place: it is the contract of the project, and not only of the server.

## Consequences

- The paths `cmd/`, `internal/` and `web/` of the previous ADRs are now in `apps/server/` and `apps/web/`. Those documents do not change.
- The image is built with `docker build --file deploy/Dockerfile .`, or with `make image`.
- Git recognizes the moved files. An open branch needs a rebase.

## Supersedes / Superseded by

Replaces the part of the layout of [ADR 0004](0004-architecture-and-repository-layout.md). The rest of it stays.
