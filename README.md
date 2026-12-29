# OpenDeploy

Lightweight, self-hosted panel to manage Docker and Podman, on its way to a complete platform to deploy applications.

**[Website](https://open-layer.github.io/OpenDeploy/)** · [Sitio en español](https://open-layer.github.io/OpenDeploy/es/) · [Documentation](docs/README.md) · [Support](https://open-layer.github.io/OpenDeploy/support/)

## Install

On a server with Linux:

```bash
curl -fsSL https://open-layer.github.io/OpenDeploy/install.sh | sudo sh
```

[The script](deploy/install.sh) looks at the server first, and installs Docker only when there is no Docker nor Podman. It ends with the address of the panel. Open it and create the first administrator: until then, whoever opens it first becomes the owner of the panel.

[The installation guide](deploy/README.md) says what the script does and its options. Then, follow [the first steps](docs/first-steps.md).

## What it does

- **Dashboard:** the resources of the server, with its processor, memory and storage in real time.
- **Containers:** create, edit, start, stop and delete them, with their logs, statistics and an interactive terminal in real time.
- **Catalog:** [applications that you install in one step](docs/catalog.md), as WordPress, Gitea or PostgreSQL, and your own templates.
- **Stacks:** applications of several containers from a [Docker Compose file](docs/stacks.md), with an editor. An update that does not start goes back.
- **Deployments from Git:** [choose a repository](docs/git.md) of GitHub, GitLab or Gitea, or upload a `.zip` with the code, and the panel builds it and runs it. A push can deploy it again, and any previous deployment can come back.
- **Agents of artificial intelligence:** programs as Claude Code or Codex [deploy what they write](docs/agents.md) with the panel, and try it in [sandboxes](docs/sandboxes.md) that do not reach your applications.
- **Updates:** the panel says [which images are old](docs/updates.md), and updates them when you say so. It also [updates itself](deploy/README.md#upgrade) with a button.
- **Projects:** groups of stacks and containers, by application, client or team.
- **Domains:** [give a name to an application](docs/domains.md), with a certificate that renews itself.
- **Backups:** [copies of the data](docs/backups.md) in another server, a NAS, another disk or S3, with a schedule, and their restoration.
- **Monitoring:** [the history of each server and container, alerts, and health checks](docs/monitoring.md) of your applications, with messages by email, Telegram or a webhook.
- **Several servers:** [add them with SSH](docs/servers.md), without installing anything on them, see how all of them are in one page, and open a terminal on each one.
- **Podman:** [servers with Podman in the place of Docker](docs/podman.md), with root or without it, and their pods.
- **Images, volumes and networks:** manage them, look at the files of a volume, see which ports are in use, and public and private registries.
- **System:** Docker events in real time, cleanup of unused resources and information about Docker Engine.
- **Access:** native authentication, users, and three roles: administrator, operator and viewer. The last two are for each server. With a [second factor, access tokens and an audit log](docs/access.md).
- **Interface:** English and Spanish, light and dark themes, on a computer or a phone.
- **API:** [a stable REST API](docs/api.md) documented with OpenAPI, which the panel also shows.

The [roadmap](docs/ROADMAP.md) lists every feature and what is done.

## Know before you use it

OpenDeploy controls Docker through its socket. Whoever manages the panel as an administrator has the power of the root user of the server, and of the other servers that it manages. See the [security model](docs/adr/0006-security-model.md) and [the record of the security audit](docs/security-audit.md), which the project did by itself.

The Compose files of the stacks and their variables are stored as plain text, with the passwords that you write in them. Protect the data of the panel and its backups.

## Build

You need Go 1.27, a C compiler and Node.js 24 or later.

```bash
make check
```

```bash
make build
```

`make` lists the other commands. To build and run the Docker image, see [deploy/README.md](deploy/README.md#install-it-from-the-source-code).

| Folder | Content |
|---|---|
| [`apps/server`](apps/server) | The backend, in Go |
| [`apps/web`](apps/web) | The interface, in React |
| [`apps/website`](apps/website) | The website |
| [`deploy`](deploy) | What installs the panel |
| [`docs`](docs) | The guides, the contract of the API and the decisions |

## Documentation

- [Roadmap and progress](docs/ROADMAP.md)
- [Architecture decisions](docs/adr/README.md)
- [Installation, upgrades and backups](deploy/README.md)
- [First steps](docs/first-steps.md)
- [The API](docs/api.md), and [its contract](docs/openapi.json)
- [Stacks and Compose files](docs/stacks.md)
- [Application catalog](docs/catalog.md)
- [Several servers](docs/servers.md)
- [Deployments from Git](docs/git.md)
- [Outdated images](docs/updates.md)
- [Domains and certificates](docs/domains.md)
- [Backups](docs/backups.md)
- [Monitoring and notifications](docs/monitoring.md)
- [Users, second factor, access tokens and audit log](docs/access.md)
- [Podman](docs/podman.md)
- [Sandboxes](docs/sandboxes.md)
- [Agents of artificial intelligence](docs/agents.md)
- [Security audit](docs/security-audit.md)
- [Releases](docs/releases.md)
- [Agent instructions](AGENTS.md)
- [Organization contribution standards](https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md)

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE). The image also contains third-party software, with [its own licenses](THIRD_PARTY_NOTICES.txt).
