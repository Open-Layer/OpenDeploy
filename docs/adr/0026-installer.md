# 0026 — A script installs the panel, and the image is in ghcr.io

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer decided on 2026-12-28, without a decision issue, that a script installs the system and looks for Docker, Kubernetes and the like, that a new panel can be reached from the Internet to configure it, and that the image 1.0.0 is published in `ghcr.io/open-layer/opendeploy`. How each part works, and the limit of one hour, wait for the review of the maintainer.

## Context

The panel was installed from its source code: a person cloned the repository, wrote a file and built the image, and reached it through a tunnel of SSH. [ADR 0007](0007-distribution-as-a-container.md) left the registry pending. Other panels are installed with one command, and are opened from a browser at once.

## Options

**What installs**

- **A script that a person downloads and runs.** One command, and it can look at the server first. Whoever runs it trusts the project with root, as with the panel itself.
- **The commands of Docker in the guide.** Nothing new to trust, but nobody looks at the server, and it needs a Docker that is already there.
- **A program that somebody downloads.** The binary of the panel could install itself. But the panel never runs an external program, and this would need it.

**Who can create the first administrator, when the panel is on the Internet**

- **Whoever opens it first, forever.** The simplest one. A panel that somebody installed and forgot gives root to the first stranger that finds it.
- **Whoever has a code of the log.** The maintainer rejected it on 2026-12-27: it is hard to understand, for something that happens once.
- **Whoever opens it first, during one hour.** The same page and nothing more to write. Who takes longer restarts the panel, which only somebody with access to the server can do.

**The registry**

- **`ghcr.io/open-layer/`**, with the token of the workflow. It is where OpenGPS publishes, and there are no more passwords.
- **Docker Hub.** It is better known, limits the downloads of who has no account, and needs a password in the repository.

## Decision

**The script**, `deploy/install.sh`

- It is for `sh`, without `bash`. All of it is inside of a function that the last line calls, so half of a download does nothing.
- It looks at everything before it changes anything: the system, the processor, root, Docker or Podman, their versions, Compose, Kubernetes, a Swarm, the memory, the disk, the ports and a previous panel. `--check` only does that part.
- It uses the engine that is there. Docker goes first, because it is the one with more tests. With none, it installs Docker with the script that Docker publishes, which knows each system. Since the version after v1.2.0 it asks for Docker or Podman first: see [ADR 0038](0038-install-the-engine.md). It downloads the whole file before running it.
- **It never installs Docker over a cluster.** The packages of Docker replace the `containerd` that Kubernetes uses. With Kubernetes or `containerd` and without Docker, it stops.
- It never changes the firewall, SSH, the users, a Swarm or a Kubernetes. It stops instead of repairing a Docker that somebody has: stopped, from snap or without Compose.
- It writes `/opt/opendeploy`, with `compose.yaml` and `.env`. With Podman, the unit is the one of `/etc/containers/systemd`. A test compares both with the files of `deploy/`.
- **It updates too.** It downloads the last version and keeps the data and the settings. The settings have the number of the version, so nothing changes until somebody runs it again. A panel that somebody installed in another way is not its own, and it stops. Since v1.2.0 it goes back to the version of before when the new one does not start: see [ADR 0033](0033-update-the-panel.md).
- The certificate of the panel has the addresses of the server. When the server only knows a private one, the script asks `checkip.amazonaws.com`, which only sees who asks. What it answers has to be an address, or it is not used.
- Its messages are in English and in Spanish. The website has a copy in each language.

**The first minutes**

- The script publishes the panel in every address of the server. `--bind 127.0.0.1` keeps it on the server.
- The setup of a panel without users closes one hour after the panel starts. From then on `POST /setup` answers `setup.closed`, and the page says how to open it again. `GET /status` says it in `setupClosed`.
- The end of the script says to create the administrator now, and shows the fingerprint of the certificate, to compare it with the one of the browser.

**The image**

- `ghcr.io/open-layer/opendeploy`, public, for `linux/amd64` and `linux/arm64`. Each version has its tag, and `latest` is the last final one.
- A maintainer starts the release workflow. It builds each image in its own processor, installs it with the script, and only then gives it the name of the version. It never replaces a version that is published. The last step installs it as anybody does.

## Consequences

- Whoever reaches a new panel first, in its first hour, can have the root of that server. The script, the guide and the website say it. A shorter time would leave out who is interrupted, and only `--bind 127.0.0.1` closes it at all.
- A restart of the server opens the setup again for one hour, if nobody created the administrator.
- Whoever controls the website or `ghcr.io/open-layer` controls the new installations. Both need the permission of a maintainer in GitHub. The panel never updates itself without an administrator who asks for it: see [ADR 0033](0033-update-the-panel.md).
- An installation needs `get.docker.com` when there is no Docker, and it only works in the systems that Docker supports. In the others, a person installs Docker first. With Podman it needs the packages of the system.
- The tests of the script start servers with systemd, which need privileges. They run in CI and on a disposable machine.

## Supersedes / Superseded by

Completes [ADR 0007](0007-distribution-as-a-container.md), whose registry was pending. Changes what [ADR 0006](0006-security-model.md) says about the first administrator.
