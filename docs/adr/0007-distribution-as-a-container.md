# 0007 — Distribution as a Docker container

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer chose the container directly on 2026-12-26, without a decision issue.
- Completed by [ADR 0026](0026-installer.md) on 2026-12-28: the registry is `ghcr.io/open-layer/opendeploy`, the release workflow publishes the image there, and a script installs it. The `Dockerfile` is in `deploy/` since [ADR 0025](0025-repository-layout.md).

## Context

`AGENTS.md` left the distribution model pending. v0.1.0 needs one way to install the panel, to document it and to test it from a clean server.

## Options

- **A binary with systemd.** One file on the host. It reads the resources of the host directly and keeps running when Docker restarts. It needs an installer for each kind of system.
- **A Docker container.** One command installs it on any server that already has Docker. The panel stops when Docker stops, and the Docker socket is mounted inside a container.
- **Both.** It doubles the documentation and the installation tests of the first version.

## Decision

OpenDeploy is distributed as a Docker image.

**Image**

- A multi-stage `Dockerfile` in the root builds the interface, then the binary, and copies only the binary to an empty image (`scratch`). Since v0.5.0 the image also has the list of authorities that check the certificates of other servers ([ADR 0012](0012-deployments-from-git.md)). There is no base system to keep updated.
- The binary is static and includes the interface ([ADR 0004](0004-architecture-and-repository-layout.md)).
- Platforms: `linux/amd64` and `linux/arm64`.

**Running it**

- The Docker socket of the host is mounted in the container.
- A volume holds the data in `/data`: the database, the certificate, the encryption key and the copies of the database.
- The container runs as a user that is not root. It receives the group of the Docker socket as an additional group, so it can use the socket without being root.
- It runs with a read-only root file system, without capabilities and with `no-new-privileges`.
- It publishes port 9700 (HTTPS).
- The image has a health check that the binary answers itself.
- `deploy/compose.yaml` and `deploy/README.md` contain the exact commands.

**Versions, upgrades and rollback**

- The tags of the image follow Semantic Versioning.
- An upgrade replaces the container and keeps the volume. On start, the panel copies the database to `/data/backups` before it applies new migrations.
- A rollback starts the previous image again with the data from before the upgrade, because migrations only go forward. That data is a backup of the volume, or that copy.

**Publication**

- The release workflow builds the image. It publishes nothing unless a maintainer starts it and approves it.
- The registry for the published image is pending. Until an image is published, the supported installation builds the image from the source code.

## Consequences

- The panel cannot run while Docker is stopped, and it cannot restart Docker.
- The panel reads the processor and the memory of the host from `/proc`, where a container sees the values of the whole host. For storage it reports the disk that holds the data of Docker, and what Docker says that images, containers and volumes use. It does not mount the file system of the host.
- Docker publishes the ports of the containers without asking firewalls such as ufw. The documentation explains how to publish the panel only on the local address and reach it through a tunnel or a proxy.
- The group of the Docker socket has a different number on each server, so the run command reads it.
