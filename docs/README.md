# Project Documentation

This directory contains project-specific documentation.

## Contents

- [Roadmap and progress checklist](ROADMAP.md)
- [Architecture decisions](adr/README.md)
- [API contract](openapi.json), which the code produces
- [Deployment and operations](../deploy/README.md)
- [Stacks and Compose files](stacks.md)
- [Application catalog and its templates](catalog.md)
- [Releases](releases.md)
- [Third-party licenses](../THIRD_PARTY_NOTICES.txt), which `make notices` writes
- [Agent instructions](../AGENTS.md)
- [Organization contribution standards](https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md)

## Guidelines

- Document approved architecture, API contracts, development commands and operational requirements as they are established.
- Keep documentation aligned with the implementation and update affected pages in the same pull request.
- Record significant decisions as ADRs before implementing them.
- Do not document unapproved features as implemented or supported.
- Never include production credentials, customer data or secrets.

The scope, architecture and technology stack of v0.1.0, v0.2.0 and v0.3.0 are approved and recorded in the [ADRs](adr/README.md).
