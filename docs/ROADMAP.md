# Roadmap and progress checklist

This page tracks what OpenDeploy includes, version by version, and what is done. The scope comes from [ADR 0001](adr/0001-product-scope-and-roadmap.md).

A box is checked only when the feature is implemented and verified. Update this page in the same change that completes a feature.

Last update: 2026-12-26.

## Summary

| Version | Main goal | Status |
|---|---|---|
| v0.1.0 | Complete Docker administration (MVP) | In progress |
| v0.2.0 | Docker Compose | Not started |
| v0.3.0 | Application catalog | Not started |
| v0.4.0 | Multi-server administration | Not started |
| v0.5.0 | Deployments from Git | Not started |
| v0.6.0 | Reverse proxy, domains and SSL | Not started |
| v0.7.0 | Backups and restoration | Not started |
| v0.8.0 | Monitoring and advanced security | Not started |
| v0.9.0 | Podman compatibility | Not started |
| v1.0.0 | First stable version | Not started |

## Done before v0.1.0

- [x] Repository with the standard structure of the organization
- [x] Agent instructions (`AGENTS.md`)
- [x] CI with the governance and secret scanning workflows of the organization
- [x] ADR process and template
- [x] Decisions for v0.1.0 recorded as ADRs 0001 to 0008
- [x] Apache 2.0 license and `NOTICE`
- [x] This checklist

## Decisions

**Approved**

- [x] Product scope and versioned roadmap — [ADR 0001](adr/0001-product-scope-and-roadmap.md)
- [x] License and reference policy — [ADR 0002](adr/0002-license-and-reference-policy.md)
- [x] Technology stack and dependencies — [ADR 0003](adr/0003-technology-stack-and-dependencies.md)
- [x] Architecture and repository layout — [ADR 0004](adr/0004-architecture-and-repository-layout.md)
- [x] REST API contract — [ADR 0005](adr/0005-rest-api-contract.md)
- [x] Security model — [ADR 0006](adr/0006-security-model.md)
- [x] Distribution as a Docker container — [ADR 0007](adr/0007-distribution-as-a-container.md)
- [x] Testing strategy and CI/CD — [ADR 0008](adr/0008-testing-strategy-and-ci.md)

**Pending.** Each one needs an ADR before its version starts.

- [ ] Registry where the image is published (first release)
- [ ] How to run Docker Compose (v0.2.0)
- [ ] Format and source of the templates (v0.3.0)
- [ ] Remote agent and its protocol (v0.4.0)
- [ ] Access to Git providers, and builds without a Dockerfile (v0.5.0)
- [ ] Reverse proxy (v0.6.0)
- [ ] Format and storage of the backups (v0.7.0)
- [ ] Notification channels (v0.8.0)
- [ ] Podman support (v0.9.0)

## Requirements for every version

Each box says whether everything that is built so far meets the requirement.

**Design**

- [ ] Modern and minimalist design
- [x] Side navigation menu
- [x] Cards to show resources
- [x] Modal windows for actions and settings
- [x] Responsive layout
- [x] Spanish and English

**Security and quality**

- [x] Native authentication, without external providers
- [x] Role-based access control (RBAC)
- [ ] Security from the first version
- [x] Versioned database migrations
- [x] API documented with OpenAPI
- [x] Unit tests
- [ ] Integration tests
- [x] End-to-end tests
- [ ] GitHub Actions for CI/CD
- [x] Conventional Commits

## v0.1.0 — Complete Docker administration (MVP)

**Foundation**

- [x] Project skeleton: server, database and embedded interface
- [x] Docker image and `deploy/compose.yaml`
- [ ] CI jobs for the backend, the interface and the image (written; they have not run on GitHub yet)
- [ ] Installation, upgrade, backup, restoration and rollback, documented and verified on a clean server

**Dashboard**

- [ ] Summary of the resources of the server
- [ ] Monitoring of CPU, memory and storage

**Containers**

- [ ] Create, edit and delete containers
- [ ] Start, stop, restart and pause
- [ ] Inspect containers
- [ ] Environment variables and ports
- [ ] Logs in real time
- [ ] Interactive terminal
- [ ] Statistics in real time

**Images**

- [ ] Pull and delete images
- [ ] Inspect images
- [ ] Tag images

**Volumes**

- [ ] Create, inspect and delete volumes

**Networks**

- [ ] Create, inspect and delete networks
- [ ] Connect and disconnect containers

**Registries**

- [ ] Manage public and private registries

**System**

- [ ] Docker events in real time
- [ ] Cleanup of resources (prune)
- [ ] Information about Docker Engine

**Authentication**

- [x] Native authentication

**Users**

- [x] Administration of users

**Security**

- [x] Roles and permissions (RBAC)

**Settings**

- [x] Spanish and English
- [x] Light and dark themes

**API**

- [ ] REST API and OpenAPI documentation

## v0.2.0 — Docker Compose

- [ ] Create and deploy stacks
- [ ] YAML editor
- [ ] Import Docker Compose files
- [ ] Environment variables and `.env` files
- [ ] Update and delete stacks

## v0.3.0 — Application catalog

- [ ] Preconfigured application templates
- [ ] One-click installation of applications
- [ ] Custom templates

## v0.4.0 — Multi-server administration

- [ ] Administration of several servers
- [ ] Remote agent of OpenDeploy
- [ ] Centralized dashboard
- [ ] Permissions per server

## v0.5.0 — Deployments from Git

**Git**

- [ ] Integration with GitHub, GitLab and Gitea
- [ ] Deployment from Git repositories

**Build**

- [ ] Build with a Dockerfile
- [ ] Build without a Dockerfile, with Buildpacks

**Deployment**

- [ ] Automatic deployment with webhooks
- [ ] Deployment history
- [ ] Rollback of deployments

## v0.6.0 — Reverse proxy, domains and SSL

- [ ] Integrated reverse proxy
- [ ] Administration of domains and subdomains
- [ ] Automatic Let's Encrypt certificates
- [ ] Custom certificates

## v0.7.0 — Backups and restoration

- [ ] Backups of volumes
- [ ] Scheduled backups
- [ ] S3-compatible storage
- [ ] Restoration of backups

## v0.8.0 — Monitoring and advanced security

**Monitoring**

- [ ] History of resource usage
- [ ] Alerts and notifications
- [ ] Health checks of applications

**Security**

- [ ] Two-factor authentication (2FA)
- [ ] Audit log

**API**

- [ ] API keys and access tokens

## v0.9.0 — Podman compatibility

- [ ] Compatibility with Podman
- [ ] Administration of rootful and rootless containers
- [ ] Administration of pods

## v1.0.0 — First stable version

- [ ] Performance optimization
- [ ] Stabilization of the API
- [ ] Security audit
- [ ] Complete documentation
