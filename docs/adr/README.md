# Architecture Decision Records (ADRs)

Use ADRs to document significant architectural and technical decisions.

## Process

1. Open a decision issue describing the problem, options, trade-offs and recommendation.
2. Obtain maintainer approval before implementing the decision.
3. Record the approved decision in a numbered Markdown file, such as `0001-example-decision.md`.
4. Link the decision issue and related pull requests.
5. Preserve historical ADRs. Supersede an existing decision with a new ADR rather than rewriting its history.

A decision that the maintainer approves directly, without a decision issue, says so in an `Approval` line in place of `Related issue`.

## ADR template

```markdown
# NNNN — Decision title

- Status: Proposed / Accepted / Rejected / Superseded
- Date: YYYY-MM-DD
- Related issue: #N

## Context

Describe the problem, constraints and motivation.

## Options

Describe the alternatives and their trade-offs.

## Decision

Record the selected option and rationale after approval.

## Consequences

Describe benefits, risks, migration implications and limitations.

## Supersedes / Superseded by

Link related ADRs when applicable.
```

## Index

| ADR | Decision | Status |
|---|---|---|
| [0001](0001-product-scope-and-roadmap.md) | Product scope and versioned roadmap | Accepted |
| [0002](0002-license-and-reference-policy.md) | Apache 2.0 license and reference policy | Accepted |
| [0003](0003-technology-stack-and-dependencies.md) | Technology stack and dependencies | Accepted |
| [0004](0004-architecture-and-repository-layout.md) | Architecture and repository layout | Accepted |
| [0005](0005-rest-api-contract.md) | REST API contract | Accepted |
| [0006](0006-security-model.md) | Security model | Accepted |
| [0007](0007-distribution-as-a-container.md) | Distribution as a Docker container | Accepted |
| [0008](0008-testing-strategy-and-ci.md) | Testing strategy and CI/CD | Accepted |
| [0009](0009-docker-compose.md) | Docker Compose | Accepted |
| [0010](0010-application-catalog.md) | Application catalog | Accepted |
| [0011](0011-several-servers.md) | Several servers | Accepted |
| [0012](0012-deployments-from-git.md) | Deployments from Git | Accepted, with details that wait for a review |
| [0013](0013-domains-and-certificates.md) | Domains and certificates | Accepted, with details that wait for a review |
| [0014](0014-backups.md) | Backups | Accepted, with details that wait for a review |
| [0015](0015-monitoring-and-notifications.md) | Monitoring and notifications | Accepted, with details that wait for a review |
| [0016](0016-second-factor-tokens-and-audit.md) | Second factor, access tokens and audit log | Accepted, with details that wait for a review |
| [0017](0017-podman.md) | Podman | Accepted, with details that wait for a review |
| [0018](0018-first-stable-version.md) | First stable version | Accepted, with details that wait for a review |
| [0019](0019-email-as-the-user.md) | The email as the user | Accepted, with details that wait for a review |
| [0020](0020-projects.md) | Projects | Accepted, with details that wait for a review |
| [0021](0021-image-updates.md) | Outdated images | Accepted, with details that wait for a review |
| [0022](0022-sandboxes.md) | Sandboxes | Accepted, with details that wait for a review |
| [0023](0023-agents.md) | Agents of artificial intelligence | Accepted, with details that wait for a review |
| [0024](0024-code-without-git.md) | Code without Git | Accepted, with details that wait for a review |
| [0025](0025-repository-layout.md) | Layout of the repository | Accepted, with details that wait for a review |
| [0026](0026-installer.md) | A script installs the panel, and its registry | Accepted, with details that wait for a review |
| [0027](0027-website.md) | The website of the project | Accepted, with details that wait for a review |
| [0028](0028-one-file-backups.md) | One file for each backup | Accepted, with details that wait for a review |
| [0029](0029-files-of-the-volumes.md) | Files of the volumes | Accepted, with details that wait for a review |
| [0030](0030-restart-the-server.md) | Restart the server | Accepted, with details that wait for a review |
| [0031](0031-password-of-ssh.md) | Enter a server with a password | Accepted, with details that wait for a review |
| [0032](0032-terminal-of-the-server.md) | Terminal of the server | Accepted, with details that wait for a review |
| [0033](0033-update-the-panel.md) | Update the panel with a button | Accepted |
| [0034](0034-how-to-build.md) | Choose how the code is built | Accepted, with details that wait for a review |
| [0035](0035-without-domains-and-catalog.md) | The interface without domains and catalog | Accepted, with details that wait for a review |
| [0036](0036-how-the-interface-looks.md) | How the interface and the website look | Accepted, with details that wait for a review |
| [0037](0037-names-inside-a-project.md) | The names inside a project | Accepted, with details that wait for a review |
| [0038](0038-install-the-engine.md) | Choose the engine, and install it on another server | Accepted, with details that wait for a review |
