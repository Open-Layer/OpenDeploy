# OpenDeploy — Agent Instructions

## Organization Standards

Read and follow:

- https://github.com/Open-Layer/.github/blob/main/AGENTS.md
- https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md

Report any inability to access these documents.

## Project Overview

OpenDeploy aims to simplify self-hosted application,
container, and infrastructure management.

## Proposed Scope

- Application deployment.
- Docker and Docker Compose management.
- Git repository integration.
- Environment variable management.
- Domain and certificate management.
- Logs and deployment monitoring.

The proposed scope requires maintainer approval
before implementation.

## Project-Specific Requirements

- Follow the principle of least privilege.
- Protect deployment credentials and secrets.
- Prevent unauthorized command execution.
- Never access production infrastructure without
  explicit authorization.
- Consider deployment rollback and recovery.
- Protect access to Docker sockets and host resources.
- Maintain isolation between applications.

## Architecture

Pending approval.

Record decisions in docs/adr/.

## Current Status

The technology stack, architecture, deployment engine,
reverse proxy, persistence, licensing, and distribution
model remain pending.

Do not implement unapproved decisions.
