# 0001 — Product scope and versioned roadmap

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue.

## Context

OpenDeploy started with a proposed scope in `AGENTS.md` and no approved product definition. Every other decision depends on what each version includes and what it leaves for later.

## Options

- **Deployment platform first.** Deploy applications from Git with a reverse proxy and domains from the first version. It is the largest first version, and it needs most of the pending decisions at once.
- **Docker administration first.** Start with a panel that manages Docker on a server, and add Compose, templates, more servers, Git deployments, the proxy and backups in later versions. Each version is useful on its own.

## Decision

OpenDeploy starts as a web panel that manages Docker on one server and grows, version by version, into a complete platform to deploy applications.

| Version | Main goal |
|---|---|
| v0.1.0 | Complete Docker administration (MVP) |
| v0.2.0 | Docker Compose |
| v0.3.0 | Application catalog |
| v0.4.0 | Multi-server administration |
| v0.5.0 | Deployments from Git |
| v0.6.0 | Reverse proxy, domains and SSL |
| v0.7.0 | Backups and restoration |
| v0.8.0 | Monitoring and advanced security |
| v0.9.0 | Podman compatibility |
| v1.0.0 | First stable version |

[docs/ROADMAP.md](../ROADMAP.md) lists every feature of every version and tracks what is done.

**v0.1.0 includes**

- **Dashboard:** summary of the resources of the server, and monitoring of the processor, the memory and the storage.
- **Containers:** create, edit and delete; start, stop, restart and pause; inspect; environment variables and ports; logs, statistics and an interactive terminal in real time.
- **Images:** pull, delete, inspect and tag.
- **Volumes:** create, inspect and delete.
- **Networks:** create, inspect and delete; connect and disconnect containers.
- **Registries:** public and private registries.
- **System:** Docker events in real time, cleanup of unused resources (prune) and information about Docker Engine.
- **Access:** native authentication, administration of users, and roles and permissions (RBAC).
- **Settings:** English and Spanish, and light and dark themes.
- **API:** REST API documented with OpenAPI.

v0.1.0 does not include anything that the table assigns to a later version.

**Requirements for every version**

- Design: modern and minimalist, with a side navigation menu, cards to show resources, modal windows for actions and settings, and a responsive layout.
- Languages: English (base language) and Spanish.
- Security from the first version, with native authentication that does not depend on external providers, and role-based access control.
- Versioned database migrations.
- Unit, integration and end-to-end tests.
- GitHub Actions for CI/CD, and Conventional Commits.
- As few third-party dependencies as possible ([ADR 0003](0003-technology-stack-and-dependencies.md)).

**Additions of v1.0.0.** On 2026-12-28, before v1.0.0, the maintainer asked for these. They go into it because no version was published, and some of them change the API:

- The user is an email address ([0019](0019-email-as-the-user.md)).
- Projects, which group stacks and containers ([0020](0020-projects.md)).
- The panel says which images are old, and updates them ([0021](0021-image-updates.md)).
- Sandboxes, and a way for agents of artificial intelligence to use the panel ([0022](0022-sandboxes.md), [0023](0023-agents.md)). With them, deploying code that is not in a repository ([0024](0024-code-without-git.md)).
- The ports in use of each server, in the networks.

## Consequences

- v0.1.0 does not deploy applications from Git and has no reverse proxy, domains or certificates. They arrive in v0.5.0 and v0.6.0.
- The decisions that only later versions need stay pending: how to run Compose (v0.2.0), the remote agent and its protocol (v0.4.0), builds without a Dockerfile (v0.5.0), the reverse proxy (v0.6.0), the storage of backups (v0.7.0) and Podman (v0.9.0). Each one needs its own ADR before it is implemented.
- The API can change between minor versions until v1.0.0, which stabilizes it.
- The first version has no audit log, two-factor authentication or API keys. They arrive in v0.8.0. [ADR 0006](0006-security-model.md) explains what v0.1.0 does instead.
