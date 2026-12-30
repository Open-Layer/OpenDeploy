# Deployment and Operations

OpenDeploy is distributed as a Docker image that mounts the Docker socket of the host. It also runs on [Podman](#install-on-podman). See [ADR 0007](../docs/adr/0007-distribution-as-a-container.md).

## Know before you install

- The panel controls Docker through its socket. Whoever can use the panel has the power of the root user of the server. See the [security model](../docs/adr/0006-security-model.md).
- The containers do not depend on the panel. They keep running when it stops, and also while it is upgraded or restored.

## Requirements

- A server with Linux, with an amd64 or arm64 processor.
- Docker Engine 19.03 or later with its Compose plugin, or [Podman](#install-on-podman) 4.4 or later. When there is none, the script installs the one that you choose.
- 256 MB of free memory. The panel uses about 20 MB when nobody uses it. It needs more for a moment to check a password, and it reached 220 MB in the tests.
- 50 MB of disk for the image, and 1 GB more if Docker or Podman has to be installed.
- A current browser on the computer or the phone of who uses the panel: Chrome or Edge 114, Safari 17, Firefox 128, or a newer version of them.

Verified on Ubuntu 26.10 (amd64) with Docker Engine 29.10 and Compose 5.8. The tests of the script install the panel with Docker on Debian 13 and Ubuntu 24.04, and with Podman on Debian 13. From there, the panel installs Podman on Debian 12 and AlmaLinux 9, and Docker on Ubuntu 22.04. The end-to-end tests of the panel run with the engines of Chrome, Firefox and Safari.

## Install

1. Enter the server with SSH and run:

   ```bash
   curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh
   ```

2. Open the address that it says, as `https://YOUR-IP:9700`. The browser warns about the certificate, because the panel created it and no authority signed it. See [The certificate](#the-certificate).

   If it does not open, allow the TCP port 9700 in the firewall of the provider of the server.

3. Create the first administrator, with an email and a password of at least 12 characters. The panel has no default user or password.

   Do it as soon as the panel starts: until then, whoever opens it first becomes its administrator, and has the power of the root user of the server. If nobody does it in one hour, the panel stops offering that page. Restart it to have another hour:

   ```bash
   sudo docker compose -p opendeploy restart
   ```

### What the script does

[`install.sh`](install.sh) looks at the server before it changes anything, and stops when something is in the way:

| It finds | What it does |
|---|---|
| Docker | It uses it. Without the Compose plugin, from snap, or stopped, it says what is missing and stops. |
| Podman without Docker | It installs the panel on Podman. |
| None of them | It asks which one you want. Docker comes from [its own script](https://docs.docker.com/engine/install/), and Podman from the packages of the system. It only asks where that Podman works: Debian 13, Ubuntu 24.04, Fedora 40, RHEL 9 and the systems of its family, or later. In the others, and when nobody can answer, it installs Docker. |
| Kubernetes, as K3s, RKE2, MicroK8s, k0s or a kubelet | It says so, and never changes it. Without Docker or Podman it stops, because installing one could break the cluster. |
| A Swarm | It says so. The panel sees its containers, and it does not manage nor change the Swarm. |
| The port 9700 in use | It stops. Choose another one with `--port`. |
| A panel that it installed | It [updates](#upgrade) it, with its data and its settings. |
| A panel that somebody installed in another way | It stops, and changes nothing. |

It writes `/opt/opendeploy`, and creates the container `opendeploy` and the volume `opendeploy_data`. It never changes the firewall, SSH or the users of the server. Only `--only-engine` lets the user of `sudo` use the engine. When the server only knows a private address, as in many clouds, it asks its public one to `checkip.amazonaws.com`, for the certificate and for the address that it says at the end.

The options go after `sh -s --`:

| Option | Meaning |
|---|---|
| `--check` | Only look at the server, and change nothing |
| `--version X.Y.Z` | Install that version, and not the last one |
| `--port PORT` | Publish the panel on another port |
| `--bind ADDRESS` | Publish it only on that address, as `127.0.0.1` |
| `--engine NAME` | Install `docker` or `podman` without asking, when there is none |
| `--only-engine NAME` | Only install that one, and not the panel. It is for [another server](../docs/servers.md#install-docker-or-podman) of a panel |
| `--lang es` | Say everything in Spanish |

```bash
curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh -s -- --check
```

### Install it without opening it to the Internet

With `--bind 127.0.0.1` the panel only answers on the server itself. Open a tunnel from your computer, and visit `https://localhost:9700`:

```bash
ssh -N -L 9700:127.0.0.1:9700 user@server
```

### Install it from the source code

It needs also the Buildx plugin, and 2 GB of free disk for the build. Run these commands in the folder `deploy` of the source code.

1. Write the settings of this server. The panel is not root: it uses the Docker socket through the group of the socket, and the number of that group is different on each server. `OPENDEPLOY_VERSION` is the version of the source code. It names the image, so an upgrade does not replace the image of the version that works.

   ```bash
   printf 'DOCKER_GID=%s\nOPENDEPLOY_BIND=127.0.0.1\nOPENDEPLOY_VERSION=1.3.0\n' "$(stat -c %g /var/run/docker.sock)" > .env
   ```

2. Build the image and start the panel. The first build takes a few minutes, because it compiles SQLite.

   ```bash
   docker compose up -d --build
   ```

3. Open the panel and create the first administrator, as above.

## Where to run the commands of this page

The next sections use `docker compose`, which reads the panel of the folder where you are: `/opt/opendeploy` with the script, and `deploy` with the source code. Without root nor the group `docker`, write `sudo` before them.

```bash
cd /opt/opendeploy
```

## Install on Podman

On a server with Podman and without Docker, systemd starts the panel. It needs Podman 4.4 or later. The other sections of this page are about Docker: here are the commands that change.

[The script](#install) installs it with the containers of root: it writes `/etc/containers/systemd/opendeploy.container`. To see the containers of another user, without root, do it by hand with [`opendeploy.container`](opendeploy.container), as this section says.

These are for the user that will have the containers, without root. For the ones of root, run them as root, without `--user`, and use the folder `/etc/containers/systemd`. The [guide of Podman](../docs/podman.md) says what each choice means.

1. Turn on the socket of Podman, and let the containers go on when that user leaves:

   ```bash
   sudo loginctl enable-linger "$USER"
   ```

   ```bash
   systemctl --user enable --now podman.socket
   ```

2. Download the image, and give it the name that the file has. To build it, run `podman build --build-arg VERSION=1.3.0 --file deploy/Dockerfile --tag opendeploy:1.3.0 .` in the root of the source code.

   ```bash
   podman pull ghcr.io/open-layer/opendeploy:1.3.0 && podman tag ghcr.io/open-layer/opendeploy:1.3.0 localhost/opendeploy:1.3.0
   ```

3. Give the file to systemd and start the panel. It starts with the server from then on.

   ```bash
   mkdir -p ~/.config/containers/systemd && cp deploy/opendeploy.container ~/.config/containers/systemd/
   ```

   ```bash
   systemctl --user daemon-reload && systemctl --user start opendeploy
   ```

4. Check that it is healthy. It says nothing when it is:

   ```bash
   podman healthcheck run opendeploy
   ```

5. Open the panel and create the first administrator, as in the last steps of [Install](#install). It only answers on the server itself, until you change `PublishPort` in that file.

| To | Command |
|---|---|
| Upgrade | Make a backup, build the new version, write it in `Image=` of the file in `~/.config/containers/systemd`, and run `systemctl --user daemon-reload && systemctl --user restart opendeploy` |
| Back up | `systemctl --user stop opendeploy`, then `(umask 077 && podman volume export opendeploy_data > opendeploy-backup.tar)`, and start it again |
| Restore | `systemctl --user stop opendeploy`, then `podman volume rm opendeploy_data && podman volume create opendeploy_data && podman volume import opendeploy_data opendeploy-backup.tar`, and start it again |
| See the log | `journalctl --user --unit opendeploy --follow` |
| Give a user a new password | `podman exec opendeploy /opendeploy admin reset-password EMAIL` |
| Remove it | `systemctl --user stop opendeploy`, delete the file and run `systemctl --user daemon-reload`. `podman volume rm opendeploy_data` deletes its data, and cannot be undone |

What is written above about the backups is true here too: whoever has that file can take control of the panel and of its servers.

## Upgrade

Make a [backup](#back-up) before.

**With the button.** When there is a new version, **Update** appears next to the name of the panel. It opens **Settings**, where an administrator updates it. The panel stops for some seconds, and the applications go on. It works in a panel that the script installed, from v1.2.0 on. The panel asks GitHub once a day whether there is a new version.

**With the script.** Run it again. It keeps the data and the settings:

```bash
curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh
```

The two ways do the same. If the new version does not start, the previous one comes back by itself with its data, and the log says why.

With the source code, put the new one in place of the old one and keep `deploy/.env`. Write the new version in its `OPENDEPLOY_VERSION`, so the image of the previous version keeps its own name, and run:

```bash
docker compose up -d --build
```

The panel changes its database by itself when the new version needs it. Before that, it copies the database to `/data/backups`, where the last 5 copies stay. An upgrade can end the sessions, and then everybody logs in again.

If the new version starts and does not work well, [go back to the previous one](#go-back-to-the-previous-version).

## Back up

The volume of the panel has everything that it needs: its database, the key that reads the credentials of the registries, and its certificate. Stop the panel while you copy it, so the copy is complete. It takes a second.

```bash
docker compose stop
```

```bash
(umask 077 && docker compose cp opendeploy:/data/. - > opendeploy-backup.tar)
```

```bash
docker compose start
```

Check that the file has at least `./opendeploy.db` and `./secret.key`:

```bash
tar -tf opendeploy-backup.tar
```

Whoever has this file can take control of the panel, read the passwords in the files and the variables of the stacks, and enter the [other servers](../docs/servers.md) of the panel. Protect it like the password of root of all of them, and keep a copy outside the server. The file `.env` is not in it.

The backup only has the data of the panel. The files of the stacks are in it, and the images, the volumes and the rest of Docker are not.

The panel can also do it by itself, with a schedule, and copy the volumes of your applications: see [Backups](../docs/backups.md).

## Restore

This replaces the data of the panel with the ones of a backup. On another server, [install](#install) the panel first, and then continue here.

1. Keep what the panel has now, in case you need it: make a backup with another name.

2. Delete the container and the data of the panel, and create them again without starting the panel:

   ```bash
   docker compose down --volumes
   ```

   ```bash
   docker compose create --no-build
   ```

3. Copy the backup into the volume. `-a` gives the files to the user of the panel.

   ```bash
   docker compose cp -a - opendeploy:/data < opendeploy-backup.tar
   ```

4. Start the panel:

   ```bash
   docker compose start
   ```

The users, their passwords, the registries, the servers and the files of the stacks are the ones of the backup, and what changed after it is lost. The panel connects to the other servers by itself, unless somebody created another SSH key after the backup: then each one needs the line of the key again. The containers do not change: a stack that somebody deployed after the backup keeps running, and the panel shows it with the file from before, or as a project from outside if it was new.

## Go back to the previous version

A version does not start with a database that a newer one changed. So going back needs the backup from before the upgrade.

1. Write the previous version in `OPENDEPLOY_VERSION`, in `.env`.

2. [Restore](#restore) the backup from before the upgrade.

If `create` says that the image does not exist, a cleanup deleted it. Run `docker compose pull`. With the source code, put the one of that version back, and run `docker compose build`.

**Without a backup.** The panel copied its database before changing it. Put that copy in the place of the database, and restore the result:

```bash
docker compose stop
```

```bash
(umask 077 && docker compose cp opendeploy:/data/. - > opendeploy-current.tar)
```

```bash
(umask 077 && mkdir opendeploy-data && tar -xf opendeploy-current.tar -C opendeploy-data)
```

```bash
ls opendeploy-data/backups
```

The name of each copy says when the panel made it, and before which change. Use the one of the upgrade:

```bash
cp opendeploy-data/backups/THE-COPY.db opendeploy-data/opendeploy.db
```

```bash
rm -f opendeploy-data/opendeploy.db-wal opendeploy-data/opendeploy.db-shm
```

```bash
(umask 077 && tar -C opendeploy-data -cf opendeploy-backup.tar .)
```

Then [restore](#restore) `opendeploy-backup.tar`, and delete `opendeploy-data`.

## Settings of the installation

`compose.yaml` reads them from `.env`, next to it. After changing one, run `docker compose up -d`. With Podman, run the script again.

| Variable | Default | Meaning |
|---|---|---|
| `OPENDEPLOY_IMAGE` | `ghcr.io/open-layer/opendeploy` | The image, without its version. Only with the script. |
| `DOCKER_GID` | None. It is required. | The group of `/var/run/docker.sock` on the server. |
| `OPENDEPLOY_BIND` | `0.0.0.0` | The address of the server that publishes the panel. `127.0.0.1` keeps it local. |
| `OPENDEPLOY_PORT` | `9700` | The port of the server that publishes the panel. |
| `OPENDEPLOY_TLS_HOSTS` | Empty. The script writes the addresses of the server. | More names or addresses for the certificate that the panel creates, separated by commas. |
| `OPENDEPLOY_VERSION` | `local` | The tag of the image. With the source code, it is also what the panel says that it is. |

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

- With the default, `0.0.0.0`, the panel answers on every address of the server, and anybody who reaches it can try to log in. After some failures they have to wait. A [second factor](../docs/access.md#second-factor) protects the administrators when somebody knows their password.
- With `OPENDEPLOY_BIND=127.0.0.1`, the panel only answers on the server itself. Reach it through [an SSH tunnel](#install-it-without-opening-it-to-the-internet).

A reverse proxy in front of the panel is not verified yet. The panel needs that the proxy keeps the `Host` header, that it lets WebSocket through, and that the browser reaches it over HTTPS.

## The certificate

The panel always serves HTTPS. On its first start it creates a certificate and keeps it in its volume, so it is the same after an upgrade.

- With a certificate of yours, in `OPENDEPLOY_TLS_CERT` and `OPENDEPLOY_TLS_KEY`, the browsers trust it.
- It is valid for `localhost`, the local addresses and what `OPENDEPLOY_TLS_HOSTS` lists. The panel replaces it by itself 30 days before it ends, or when that list changes.
- Browsers warn about it, because no authority signed it. To check that you are talking to your panel, compare the fingerprint that the browser shows with the one of the server:

  ```bash
  docker compose cp opendeploy:/data/tls/cert.pem - | tar -xO | openssl x509 -noout -fingerprint -sha256
  ```

## How the container runs

`compose.yaml` starts the panel with the least that it needs:

- A user that is not root (`10001`), with the group of the Docker socket.
- A read-only file system. It only writes to its volume.
- No capabilities, and no way to gain privileges.
- A health check, which the binary answers itself.

## Data

The volume `opendeploy_data` holds everything that the panel stores, in `/data`. Only the user of the panel can read it.

| File | Content |
|---|---|
| `opendeploy.db` | The users with the hashes of their passwords and their encrypted second factors, the sessions, the hashes of the access tokens, the audit log, the registries, the accounts of Git and the destinations of the backups with their encrypted credentials, the servers and the encrypted SSH key that enters them, the domains and the encrypted keys of your certificates, the stacks with their files and variables as plain text, the templates that somebody wrote, the history of the servers and the containers, the health checks, the alerts, and the ways to notify with their encrypted passwords. |
| `secret.key` | The key that encrypts those credentials and the SSH key. Without it, they have to be written again, a user with a second factor needs a recovery code, the panel creates another SSH key that each server needs, and the next deployment of each stack creates its containers again. |
| `tls/` | The certificate that the panel created, and its key. |
| `backups/` | The copies of the database that the panel makes before an upgrade changes it. |
| `code/` | The code that somebody uploaded to deploy it without a repository. |

## Logs

The panel writes one JSON line for each event to the log of its container. Logins, failed logins, changes of users and of stacks, and refused requests are lines with the message `security event`.

The lines never have passwords, session tokens, cookies, the query of a request, or the file and the variables of a stack.

```bash
docker compose logs -f
```

## Users and access

- An administrator manages the users and their roles in the panel. The [security model](../docs/adr/0006-security-model.md) says what each role can do.
- After 5 failed logins of an account from an address, the next ones have to wait, from 30 seconds up to 15 minutes. Through a tunnel or a proxy, everybody has the same address, so the failures of one person can make the others wait.
- A session ends after 12 hours without use, and after 7 days in any case.
- Each user can turn on a second factor in **Settings**, and create tokens for programs. The **Audit log** says what each person did. See [their guide](../docs/access.md).

When nobody can log in, give a user a new password from the server. The command prints a new random password once, ends the sessions of that user and enables it. It also turns off its second factor and deletes its access tokens:

```bash
docker compose exec opendeploy /opendeploy admin reset-password EMAIL
```

## Alerts

The panel finds problems from the first minute, and shows them in **Alerts**. To receive them by email, in Telegram or in a webhook, an administrator adds them in **Notifications**. See [their guide](../docs/monitoring.md).

## Other servers

The panel also manages the Docker of other servers, which it enters with SSH. Nothing is installed on them. [Several servers](../docs/servers.md) says how to add one, and what to do when it does not connect.

## Stop and remove

Stop the panel and keep its data:

```bash
docker compose down
```

Remove its data too. This cannot be undone:

```bash
docker compose down --volumes
```

If the server had domains with v1.2.0 or before, their proxy is another container, `opendeploy-proxy`, and it goes on without the panel. To remove it too, [turn it off with the API](../docs/api.md#what-only-the-api-has) before. If the panel has a domain, the proxy is in its network, and `down` cannot delete that network while it is there.

## When something does not work

The log of the panel says why it does not start, and what it cannot do:

```bash
docker compose logs --tail 20
```

| What happens | Why, and what to do |
|---|---|
| `required variable DOCKER_GID is missing a value` | The file `.env` is not next to `compose.yaml`, or it has no `DOCKER_GID`. Run the script again, or do the first step of [the installation from the source code](#install-it-from-the-source-code). |
| The panel works, but it says that Docker does not answer, and the log has `permission denied while trying to connect to the docker API` | `DOCKER_GID` is not the group of the socket. Write the number that `stat -c %g /var/run/docker.sock` prints, and run `up -d` again. |
| `Bind for … failed: port is already allocated` | Something else uses the port. Choose another one in `OPENDEPLOY_PORT`. |
| The container restarts again and again, and the log has `the database comes from a newer version of OpenDeploy` | An older version started with the data of a newer one. Use the newer version, or [go back with a backup](#go-back-to-the-previous-version). |
| Nobody can log in | [Give a user a new password](#users-and-access). |
| The panel does not enter any of the other servers after restoring a backup | The SSH key is not the one that they have. In **Servers**, copy the line of **SSH key** to each one. |
| The credentials of the registries cannot be read | `secret.key` is not the one that encrypted them. Restore it with its database, or write the credentials again. |

## Limits

- The panel cannot stop, change or upgrade its own container. Do that from the server.
- A cleanup of unused images, from the panel or with `docker image prune -a`, deletes the image of the previous version. Going back then needs to build it again.
- When the panel stops, the deployment of a stack that is running stops too, and the stack says that it was interrupted. Deploy it again.
- The panel only reaches the other servers that it can enter with SSH. See [Several servers](../docs/servers.md#what-it-does-not-do).

Use documented, reproducible procedures. Do not commit real secrets, access production without authorization, or execute destructive operations without explicit approval.
