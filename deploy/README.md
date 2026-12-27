# Deployment and Operations

OpenDeploy is distributed as a Docker image that mounts the Docker socket of the host. See [ADR 0007](../docs/adr/0007-distribution-as-a-container.md).

> **Status:** in development. This page only has what is implemented and verified. The panel has its login, its users, the dashboard and the section of the system, but it does not manage containers yet.

## Know before you install

- The panel controls Docker through its socket. Whoever can use the panel has the power of the root user of the server. See the [security model](../docs/adr/0006-security-model.md).
- No image is published yet. The installation builds it from the source code.
- Upgrades, backups, restoration and rollback are not documented yet.

## Requirements

- A Linux server with Docker Engine and its Compose and Buildx plugins.
- The source code of OpenDeploy on that server.

Verified on Ubuntu 26.10 (amd64) with Docker Engine 29.10, Buildx 0.39 and Compose 5.8.

## Install

Run the commands from the root of the source code.

1. Write the settings of this server. The panel is not root: it uses the Docker socket through the group of the socket, and the number of that group is different on each server.

   ```bash
   printf 'DOCKER_GID=%s\nOPENDEPLOY_BIND=127.0.0.1\n' "$(stat -c %g /var/run/docker.sock)" > deploy/.env
   ```

2. Build the image and start the panel. The first build takes a few minutes, because it compiles SQLite.

   ```bash
   docker compose -f deploy/compose.yaml up -d --build
   ```

3. Check that it is healthy.

   ```bash
   docker compose -f deploy/compose.yaml ps
   ```

4. Open the panel. With `OPENDEPLOY_BIND=127.0.0.1` it only answers on the server itself, so open a tunnel from your computer and visit `https://localhost:9700`.

   ```bash
   ssh -N -L 9700:127.0.0.1:9700 user@server
   ```

The browser warns about the certificate, because the panel created it and no authority signed it. See [The certificate](#the-certificate).

5. Create the first administrator. The panel has no default user or password: its first page asks for a setup token, which the panel writes to its log each time it starts, until that user exists.

   ```bash
   docker compose -f deploy/compose.yaml logs | grep setup_token
   ```

   The password needs at least 12 characters. This user has the power of the root user of the server.

## Settings of the installation

`deploy/compose.yaml` reads them from `deploy/.env`.

| Variable | Default | Meaning |
|---|---|---|
| `DOCKER_GID` | None. It is required. | The group of `/var/run/docker.sock` on the server. |
| `OPENDEPLOY_BIND` | `0.0.0.0` | The address of the server that publishes the panel. `127.0.0.1` keeps it local. |
| `OPENDEPLOY_PORT` | `9700` | The port of the server that publishes the panel. |
| `OPENDEPLOY_TLS_HOSTS` | Empty | More names or addresses for the certificate that the panel creates, separated by commas. |
| `OPENDEPLOY_VERSION` | `local` | The tag of the image, and the version that the panel reports. |

## Settings of the panel

The panel reads them from the environment of its container. Each one has a safe default, and the panel does not start with a variable that it does not know. `opendeploy help` lists them.

| Variable | Default | Meaning |
|---|---|---|
| `OPENDEPLOY_LISTEN` | `:9700` | The address where the panel listens, inside the container. |
| `OPENDEPLOY_DATA_DIR` | `/data` | The directory of the database, the certificate and the keys. |
| `OPENDEPLOY_TLS` | `auto` | `auto` creates a certificate. `custom` uses the one of the two variables below. `off` serves plain HTTP, only for a proxy on the same host that terminates TLS. |
| `OPENDEPLOY_TLS_CERT`, `OPENDEPLOY_TLS_KEY` | Empty | The files of your own certificate and its key. |
| `OPENDEPLOY_TLS_HOSTS` | Empty | More names or addresses for the certificate that the panel creates. |
| `OPENDEPLOY_DOCKER_HOST` | `unix:///var/run/docker.sock` | The address of Docker Engine. |
| `OPENDEPLOY_LOG_LEVEL` | `info` | `debug`, `info`, `warn` or `error`. |
| `OPENDEPLOY_LOG_FORMAT` | `json` | `json` or `text`. |

## Network exposure

Docker publishes the ports of the containers without asking firewalls such as ufw. A rule of ufw that denies port 9700 does not close it.

- With `OPENDEPLOY_BIND=127.0.0.1`, the panel only answers on the server itself. Reach it through an SSH tunnel, as above.
- With the default, `0.0.0.0`, the panel answers on every address of the server, and anybody who reaches it can try to log in. Create the first administrator before you publish it this way.

## The certificate

The panel always serves HTTPS. On its first start it creates a certificate and keeps it in its volume, so it is the same after an upgrade.

- It is valid for `localhost`, the local addresses and what `OPENDEPLOY_TLS_HOSTS` lists. The panel replaces it by itself 30 days before it ends, or when that list changes.
- Browsers warn about it, because no authority signed it. To check that you are talking to your panel, compare the fingerprint that the browser shows with the one of the server:

  ```bash
  docker compose -f deploy/compose.yaml cp opendeploy:/data/tls/cert.pem - | tar -xO | openssl x509 -noout -fingerprint -sha256
  ```

## How the container runs

`deploy/compose.yaml` starts the panel with the least that it needs:

- A user that is not root (`10001`), with the group of the Docker socket.
- A read-only file system. It only writes to its volume.
- No capabilities, and no way to gain privileges.
- A health check, which the binary answers itself.

## Data

The volume `opendeploy_data` holds everything that the panel stores, in `/data`: the database, with the users and the hashes of their passwords, the certificate and its key. Only the user of the panel can read it.

## Logs

The panel writes one JSON line for each event to the log of its container. Logins, failed logins, changes of users and refused requests are lines with the message `security event`.

The lines never have passwords, session tokens, cookies or the query of a request. The setup token is the exception: it is only valid until the first administrator exists.

```bash
docker compose -f deploy/compose.yaml logs -f
```

## Users and access

- An administrator manages the users and their roles in the panel. The [security model](../docs/adr/0006-security-model.md) says what each role can do.
- After 5 failed logins of an account from an address, the next ones have to wait, from 30 seconds up to 15 minutes.
- A session ends after 12 hours without use, and after 7 days in any case.

When nobody can log in, give a user a new password from the server. The command prints a new random password once, ends the sessions of that user and enables it:

```bash
docker compose -f deploy/compose.yaml exec opendeploy /opendeploy admin reset-password USERNAME
```

## Stop and remove

Stop the panel and keep its data:

```bash
docker compose -f deploy/compose.yaml down
```

Remove its data too. This cannot be undone:

```bash
docker compose -f deploy/compose.yaml down --volumes
```

## Not documented yet

Before publishing them, these procedures must be implemented and verified:

- Resource requirements.
- Upgrade, migration and rollback.
- Backups and tested restoration.
- Troubleshooting and operational limitations.

Use documented, reproducible procedures. Do not commit real secrets, access production without authorization, or execute destructive operations without explicit approval.
