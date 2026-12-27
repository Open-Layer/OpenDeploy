# OpenDeploy

Lightweight, self-hosted panel to manage Docker, on its way to a complete platform to deploy applications.

> **Status:** in development. The panel has its login, its users, the dashboard and the section of the system, but it does not manage containers yet. There is no version to install.

## What v0.1.0 will include

- **Dashboard:** the resources of the server, with its processor, memory and storage.
- **Containers:** create, edit, start, stop and delete them, with their logs, statistics and an interactive terminal in real time.
- **Images, volumes and networks:** manage them, and public and private registries.
- **System:** Docker events in real time, cleanup of unused resources and information about Docker Engine.
- **Access:** native authentication, users, and roles and permissions.
- **Interface:** English and Spanish, light and dark themes, on a computer or a phone.
- **API:** a REST API documented with OpenAPI.

Later versions add Docker Compose, an application catalog, several servers, deployments from Git, a reverse proxy with domains and certificates, backups, monitoring and Podman. The [roadmap](docs/ROADMAP.md) lists every feature and what is done.

## Know before you use it

OpenDeploy controls Docker through its socket. Whoever manages the panel as an administrator has the power of the root user of the server. See the [security model](docs/adr/0006-security-model.md).

## Build

You need Go 1.27, a C compiler and Node.js 24 or later.

```bash
make check
```

```bash
make build
```

`make` lists the other commands. To build and run the Docker image, see [deploy/README.md](deploy/README.md).

## Documentation

- [Roadmap and progress](docs/ROADMAP.md)
- [Architecture decisions](docs/adr/README.md)
- [API contract](docs/openapi.json)
- [Deployment and operations](deploy/README.md)
- [Agent instructions](AGENTS.md)
- [Organization contribution standards](https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md)

## License

Apache License 2.0. See [LICENSE](LICENSE) and [NOTICE](NOTICE).
