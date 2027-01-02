# Roadmap and progress checklist

This page tracks what OpenDeploy includes, version by version, and what is done. The scope comes from [ADR 0001](adr/0001-product-scope-and-roadmap.md).

A box is checked only when the feature is implemented and verified. Update this page in the same change that completes a feature.

Last update: 2026-12-30.

## Summary

| Version | Main goal | Status |
|---|---|---|
| v0.1.0 | Complete Docker administration (MVP) | Implemented |
| v0.2.0 | Docker Compose | Implemented |
| v0.3.0 | Application catalog | Implemented |
| v0.4.0 | Multi-server administration | Implemented |
| v0.5.0 | Deployments from Git | Implemented |
| v0.6.0 | Reverse proxy, domains and SSL | Implemented |
| v0.7.0 | Backups and restoration | Implemented |
| v0.8.0 | Monitoring and advanced security | Implemented |
| v0.9.0 | Podman compatibility | Implemented |
| v1.0.0 | First stable version | Implemented. It is the first version that is published |
| v1.1.0 | What the maintainer asked for after using v1.0.0 | Implemented |
| v1.2.0 | What the maintainer asked for after using v1.1.0 | Implemented |
| v1.3.0 | What the maintainer asked for after using v1.2.0 | Implemented |
| v1.4.0 | What the maintainer asked for after using v1.3.0 | Implemented |
| v1.5.0 | What the maintainer asked for after using v1.4.0 | Implemented |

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
- [x] How to run Docker Compose — [ADR 0009](adr/0009-docker-compose.md)
- [x] Application catalog — [ADR 0010](adr/0010-application-catalog.md)
- [x] Several servers, over SSH — [ADR 0011](adr/0011-several-servers.md)
- [x] Access to Git providers with a token — [ADR 0012](adr/0012-deployments-from-git.md). The rest of that document waits for a review
- [x] Caddy as the reverse proxy — [ADR 0013](adr/0013-domains-and-certificates.md). The rest of that document waits for a review
- [x] Backups with rsync, to several destinations, and without encryption — [ADR 0014](adr/0014-backups.md). The rest of that document waits for a review
- [x] Notifications by email, Telegram and webhook, in their own section — [ADR 0015](adr/0015-monitoring-and-notifications.md). The rest of that document waits for a review
- [x] Second factor, access tokens and audit log, as parts of v0.8.0 — [ADR 0016](adr/0016-second-factor-tokens-and-audit.md). How each one works waits for a review
- [x] Podman, with root and without it, and its pods — [ADR 0017](adr/0017-podman.md). How it works waits for a review
- [x] What the first stable version is — [ADR 0018](adr/0018-first-stable-version.md). What exactly is stable waits for a review
- [x] An email address as the user — [ADR 0019](adr/0019-email-as-the-user.md). How it works waits for a review
- [x] Projects that group stacks and containers — [ADR 0020](adr/0020-projects.md). How they work waits for a review
- [x] Saying which images are old, and updating them — [ADR 0021](adr/0021-image-updates.md). How it works waits for a review
- [x] Sandboxes, also for agents of artificial intelligence — [ADR 0022](adr/0022-sandboxes.md). How they work waits for a review
- [x] A way for those agents to use the panel — [ADR 0023](adr/0023-agents.md). How it works waits for a review
- [x] Code without a repository — [ADR 0024](adr/0024-code-without-git.md). How it works waits for a review

- [x] The layout of the other projects of Open-Layer — [ADR 0025](adr/0025-repository-layout.md). Where each file goes waits for a review
- [x] A script that installs the panel, a new panel that can be on the Internet, and `ghcr.io/open-layer/opendeploy` as the registry — [ADR 0026](adr/0026-installer.md). How it works, and the hour to create the first administrator, wait for a review
- [x] A public website at the address of GitHub — [ADR 0027](adr/0027-website.md). What it has waits for a review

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
- [x] Security from the first version (a review of each version, and [one of the whole panel](security-audit.md) before v1.0.0; what they found is fixed)
- [x] Versioned database migrations
- [x] API documented with OpenAPI
- [x] Unit tests
- [x] Integration tests
- [x] End-to-end tests
- [x] GitHub Actions for CI/CD: the checks run on each pull request, and a maintainer starts the release workflow
- [x] Conventional Commits

## v0.1.0 — Complete Docker administration (MVP)

**Foundation**

- [x] Project skeleton: server, database and embedded interface
- [x] Docker image and `deploy/compose.yaml`
- [x] CI jobs for the backend, the interface and the image, which run on each pull request
- [x] Installation, upgrade, backup, restoration and rollback, documented and verified on a clean server
- [x] Third-party licenses in the image
- [x] Release workflow and its guide. It published the image of v1.0.0

**Dashboard**

- [x] Summary of the resources of the server
- [x] Monitoring of CPU, memory and storage

**Containers**

- [x] Create, edit and delete containers
- [x] Start, stop, restart and pause
- [x] Inspect containers
- [x] Environment variables and ports
- [x] Logs in real time
- [x] Interactive terminal
- [x] Statistics in real time
- [x] Processor and memory of each container in the list, and the list in the order of what they use

**Images**

- [x] Pull and delete images
- [x] Inspect images
- [x] Tag images

**Volumes**

- [x] Create, inspect and delete volumes

**Networks**

- [x] Create, inspect and delete networks
- [x] Connect and disconnect containers

**Registries**

- [x] Manage public and private registries

**System**

- [x] Docker events in real time
- [x] Cleanup of resources (prune)
- [x] Information about Docker Engine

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

- [x] REST API and OpenAPI documentation

## v0.2.0 — Docker Compose

- [x] Create and deploy stacks
- [x] YAML editor
- [x] Import Docker Compose files
- [x] Environment variables and `.env` files
- [x] Update and delete stacks
- [x] Start, stop and restart stacks, and the projects that `docker compose` created
- [x] The previous container comes back when a new one does not start
- [x] Guide of the stacks, in [docs/stacks.md](stacks.md)

## v0.3.0 — Application catalog

- [x] Preconfigured application templates: Adminer, Gitea, Grafana, MariaDB, Metabase, PostgreSQL, Umami, Uptime Kuma, Valkey and WordPress
- [x] One-click installation of applications
- [x] Custom templates
- [x] Each template of the project is installed on a real Docker, and answers
- [x] Guide of the catalog, in `docs/catalog.md`, until v1.2.0

## v0.4.0 — Multi-server administration

- [x] Administration of several servers
- [x] Connection over SSH, without an agent, from a form of the panel
- [x] Detection of Docker on each server
- [x] Centralized dashboard
- [x] Permissions per server
- [x] A deployment goes on when the connection comes back
- [x] Guide of the servers, in [docs/servers.md](servers.md)
- [ ] The guide, followed on a second clean server (it was verified with a container that has its own SSH and Docker)

## v0.5.0 — Deployments from Git

**Git**

- [x] Integration with GitHub, GitLab and Gitea
- [x] Deployment from Git repositories

**Build**

- [x] Build with a Dockerfile
- [x] Build without a Dockerfile, with Buildpacks

**Deployment**

- [x] Automatic deployment with webhooks
- [x] Deployment history
- [x] Rollback of deployments
- [x] Guide of the deployments from Git, in [docs/git.md](git.md)
- [ ] An account of GitHub and one of GitLab with a real token (the client was verified with a real Gitea, and with public repositories of the other two)

## v0.6.0 — Reverse proxy, domains and SSL

- [x] Integrated reverse proxy
- [x] Administration of domains and subdomains
- [x] Automatic Let's Encrypt certificates
- [x] Custom certificates
- [x] A domain for the panel itself
- [x] Guide of the domains, in `docs/domains.md`
- [ ] A certificate from the real Let's Encrypt, for a domain on the Internet (it was verified with Pebble, the test server of Let's Encrypt)

## v0.7.0 — Backups and restoration

- [x] Backups of volumes, with rsync
- [x] Scheduled backups
- [x] Several destinations: a server with SSH, a server of rsync, a folder and S3
- [x] S3-compatible storage
- [x] Restoration of backups
- [x] Backups of a stack, of the whole server and of the panel itself
- [x] Guide of the backups, in [docs/backups.md](backups.md)
- [ ] A copy to a storage of Amazon, Cloudflare or Backblaze (S3 was verified with versitygw, a server of S3 that runs in the tests)

## v0.8.0 — Monitoring and advanced security

**Monitoring**

- [x] History of resource usage, of each server and each container
- [x] Alerts, which work from the start
- [x] Notifications by email, Telegram and webhook
- [x] Health checks of applications
- [x] Guide of the monitoring, in [docs/monitoring.md](monitoring.md)
- [ ] A message through a real server of email and a real bot of Telegram (both were verified with servers of the tests)

**Security**

- [x] Two-factor authentication (2FA)
- [x] Audit log, with its filters and its download

**API**

- [x] API keys and access tokens
- [x] Guide of the three, in [docs/access.md](access.md)

## v0.9.0 — Podman compatibility

- [x] Compatibility with Podman, in the servers that the panel enters with SSH
- [x] Administration of rootful and rootless containers
- [x] Administration of pods
- [x] The panel itself on Podman, with its unit of systemd, its backup and its restoration
- [x] Guide of Podman, in [docs/podman.md](podman.md)
- [x] The image of the panel built with Podman, with root and without it

## v1.0.0 — First stable version

**Additions that the maintainer asked for on 2026-12-28**

- [x] The user is an email address, and the notifications by email go to the users
- [x] Ports in use of each server, and the containers that want the same one
- [x] Projects, which group stacks and containers
- [x] Images that are old: the panel finds them, and updates the container or the stack
- [x] Sandboxes with limits, which end by themselves
- [x] Agents of artificial intelligence use the panel, with the Model Context Protocol
- [x] Code without a repository: a `.zip` or a `.tar.gz`, or the files that an agent writes
- [x] Guides: [updates](updates.md), [sandboxes](sandboxes.md) and [agents](agents.md)
- [ ] A real program with an agent, as Claude Code (the protocol was verified over HTTP, with the configuration that the page shows)

**The first stable version**

- [x] Performance optimization: the interface downloads first the page that somebody opens, and the database was measured with a lot of data
- [x] Stabilization of the API, with a test that fails when a change breaks its clients
- [x] Security audit by the project itself, in [docs/security-audit.md](security-audit.md)
- [ ] Security audit by somebody outside of the project
- [x] Complete documentation, with [the first steps](first-steps.md) and [the guide of the API](api.md)
- [x] [The release](https://github.com/Open-Layer/OpenDeploy/releases/tag/v1.0.0), with a public image. The command of the website installs it on Debian, on Ubuntu and on a server with Podman

**Installation and website**

- [x] The folders of the other projects of Open-Layer
- [x] A script that looks at the server, installs the panel and updates it. Its tests start servers of Debian and Ubuntu without Docker, and one with Podman
- [x] The first configuration from the Internet, which closes by itself after one hour
- [x] A website in English and Spanish, with the command that installs the panel
- [x] Its requirements and compatibility, its pages of support, privacy and terms, more images, and the stars of the project. The texts wait for a review

## v1.1.0 — After using v1.0.0

The maintainer asked for these changes on 2026-12-29.

**Backups**

- [x] Each copy is one compressed file, `backup.tar.gz`. The ones of v1.0.0 are still restored
- [x] The schedule is a line of cron, in UTC, which the form explains
- [x] Additional flags for a storage of S3
- [x] The tab **Backup** of a container, which creates a plan for its volumes
- [x] The limit of speed and the choice of compression are not there anymore

**Containers, volumes and networks**

- [x] The files of a volume: its folders, the text of a file, and its download
- [x] A network created from the form of a container
- [x] A network for each new project
- [x] The table of the ports in use, in another order

**Interface**

- [x] The variables of a stack are hidden until somebody shows them, in a large editor
- [x] The version of OpenDeploy, next to its name
- [x] The password of the server of email, which was not in the form
- [x] Every repository of an account of GitHub, also the ones of its organizations
- [x] The pages do not lose what a person writes, and show the changes, on a server where a lot happens
- [x] Shorter texts, and **Channels** instead of **Ways to notify**

## v1.2.0 — After using v1.1.0

The maintainer asked for these changes on 2026-12-29.

- [x] Looking for newer images from the page of a container or a stack
- [x] Restarting a whole server — [ADR 0030](adr/0030-restart-the-server.md). It was tried on Debian, on Ubuntu and with Podman, and not with SELinux enforcing
- [x] The list of outdated images without its last text
- [x] Saving a container again at once after a change that failed
- [x] Entering a server with a password — [ADR 0031](adr/0031-password-of-ssh.md)
- [x] A terminal of the server itself — [ADR 0032](adr/0032-terminal-of-the-server.md). It was tried with Docker and with Podman, and not with SELinux enforcing
- [x] Updating the panel with a button, and going back when the new version does not start — [ADR 0033](adr/0033-update-the-panel.md)
- [x] What a token of GitHub needs to see the private repositories, in the form and in the list of repositories
- [x] Every repository of an account of Git, when somebody opens it
- [x] Less text in the forms, a list of files that moves, and a line of cron that starts empty

## v1.3.0 — After using v1.2.0

The maintainer asked for these changes on 2026-12-29.

- [x] Choosing how the code is built, with Railpack as the first choice — [ADR 0034](adr/0034-how-to-build.md)
- [x] A new form to deploy code, with less text
- [x] The interface without domains and catalog, until they have another design — [ADR 0035](adr/0035-without-domains-and-catalog.md)
- [x] A review of every page of the panel and of the website: fewer texts, boxes and badges, and the same rules in all of them — [ADR 0036](adr/0036-how-the-interface-looks.md)
- [x] Choosing the project while something is created, with its name at the start — [ADR 0037](adr/0037-names-inside-a-project.md)
- [x] The script asks for Docker or Podman — [ADR 0038](adr/0038-install-the-engine.md)
- [x] Installing Docker or Podman on another server — [ADR 0038](adr/0038-install-the-engine.md). It was tried on Debian 12, Ubuntu 22.04 and AlmaLinux 9, and not with SELinux enforcing

## v1.4.0 — After using v1.3.0

The maintainer asked for these changes on 2027-01-01.

- [x] The domains in the interface again: while an application is created, in its page and in a list, with HTTPS only where somebody turns it on — [ADR 0039](adr/0039-domains-again.md)
- [x] Its tests against a real Docker, and the ones of the engine against Podman too
- [ ] A certificate from the real Let's Encrypt, for a domain on the Internet

## v1.5.0 — After using v1.4.0

The maintainer asked for these changes on 2027-01-02.

- [x] More tools for the agents: containers, domains, volumes, networks, images and restarting the server — [ADR 0040](adr/0040-more-tools-for-the-agents.md)
- [x] The ones of containers, domains, volumes, networks and images against a real Docker, in the end-to-end tests
- [ ] Restarting a server with a tool, outside of the tests with a simulated engine. It is the operation of the panel, which `make install-test` tries
