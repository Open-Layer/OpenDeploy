# Project Documentation

This directory contains project-specific documentation.

## Contents

- [Roadmap and progress checklist](ROADMAP.md)
- [Architecture decisions](adr/README.md)
- [Deployment and operations](../deploy/README.md)
- [First steps](first-steps.md)
- [The API](api.md), and [its contract](openapi.json), which the code produces
- [Stacks and Compose files](stacks.md)
- [Application catalog and its templates](catalog.md)
- [Several servers](servers.md)
- [Deployments from Git](git.md)
- [Outdated images](updates.md)
- [Domains and certificates](domains.md)
- [Backups](backups.md)
- [Monitoring and notifications](monitoring.md)
- [Users, second factor, access tokens and audit log](access.md)
- [Podman](podman.md)
- [Sandboxes](sandboxes.md)
- [Agents of artificial intelligence](agents.md)
- [Security audit](security-audit.md)
- [Releases](releases.md)
- [Brand](brand/README.md)
- [Third-party licenses](../THIRD_PARTY_NOTICES.txt), which `make notices` writes
- [Agent instructions](../AGENTS.md)
- [Organization contribution standards](https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md)

## Guidelines

- Document approved architecture, API contracts, development commands and operational requirements as they are established.
- Keep documentation aligned with the implementation and update affected pages in the same pull request.
- Record significant decisions as ADRs before implementing them.
- Do not document unapproved features as implemented or supported.
- Never include production credentials, customer data or secrets.

The scope, architecture and technology stack of v0.1.0 to v1.0.0 are recorded in the [ADRs](adr/README.md). Each one says what the maintainer approved, and what waits for a review.
