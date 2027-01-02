# OpenDeploy — Agent Instructions

## Organization Standards

Read and follow:

- https://github.com/Open-Layer/.github/blob/main/AGENTS.md
- https://github.com/Open-Layer/.github/blob/main/CONTRIBUTING.md

Report any inability to access these documents.

## Project Overview

OpenDeploy is a self-hosted web panel that manages
Docker on a server. It grows, version by version, into
a complete platform to deploy applications.

## Approved Scope

v0.1.0 is the complete administration of Docker:

- Dashboard with the resources of the server.
- Containers, images, volumes, networks and registries.
- Logs, statistics, events and an interactive terminal
  in real time.
- Prune and information about Docker Engine.
- Native authentication, users, and roles and
  permissions (RBAC).
- English and Spanish, and light and dark themes.
- REST API documented with OpenAPI.

v0.2.0 adds Docker Compose: stacks that are created,
edited in YAML, imported, updated and deleted. See
docs/adr/0009-docker-compose.md.

v0.3.0 adds an application catalog: templates that are
installed as stacks, and templates of the users. See
docs/adr/0010-application-catalog.md.

v0.4.0 adds several servers, which the panel enters with
SSH. See docs/adr/0011-several-servers.md.

v0.5.0 adds deployments from Git: the panel builds the
repositories of GitHub, GitLab and Gitea, and runs them
as stacks. See docs/adr/0012-deployments-from-git.md.

v0.6.0 adds domains and certificates: the panel installs
Caddy on each server, and gives names to the
applications. See docs/adr/0013-domains-and-certificates.md.

v0.7.0 adds backups: rsync copies the volumes, the
stacks and the panel to other places, and S3 too. See
docs/adr/0014-backups.md.

v0.8.0 adds monitoring, and a second factor, access tokens
and an audit log. See
docs/adr/0015-monitoring-and-notifications.md and
docs/adr/0016-second-factor-tokens-and-audit.md.

v0.9.0 adds Podman, with root and without it, and its pods.
See docs/adr/0017-podman.md.

v1.0.0 makes the API stable. See
docs/adr/0018-first-stable-version.md and
docs/security-audit.md. It also adds what the maintainer
asked for before it: the email as the user, projects,
outdated images, sandboxes, agents of artificial
intelligence, and code without Git. See docs/adr/0019 to
0024. The maintainer also asked for the layout of the
other projects, a script that installs the panel, and a
public website. See docs/adr/0025 to 0027.

v1.1.0 is what the maintainer asks for after using v1.0.0:
backups in one file, with a schedule of cron and more flags
for S3, the files of the volumes, a network for each
project, and a simpler interface. See docs/adr/0028 and
0029, and docs/ROADMAP.md.

v1.2.0 is what the maintainer asks for after using v1.1.0:
looking for newer images from a container or a stack,
restarting a server, a terminal of the server, servers with a
password, and a button that updates the panel. See
docs/adr/0030 to 0033.

v1.3.0 is what the maintainer asks for after using v1.2.0:
choosing how the code is built, an interface
without domains and catalog, which only the API keeps, the
same rules for how every page looks, names that start with
their project, and installing Docker or Podman, on the
server of the panel or on another one. See docs/adr/0034 to
0038.

v1.4.0 is what the maintainer asks for after using v1.3.0:
domains in the interface again, with another design. See
docs/adr/0039-domains-again.md.

v1.5.0 is what the maintainer asks for after using v1.4.0:
more tools for the agents. See
docs/adr/0040-more-tools-for-the-agents.md.

See docs/adr/0001-product-scope-and-roadmap.md for the
scope of each version, and docs/ROADMAP.md for what is
done. Update docs/ROADMAP.md in the same change that
completes a feature.

## Project-Specific Requirements

- Follow the principle of least privilege.
- Protect deployment credentials and secrets.
- Prevent unauthorized command execution.
- Never access production infrastructure without
  explicit authorization.
- Consider deployment rollback and recovery.
- Protect access to Docker sockets and host resources.
- Maintain isolation between applications.
- Use as few third-party dependencies as possible.
  Prefer the standard library and code of the project.
  A new dependency needs maintainer approval and its
  reason in an ADR. See
  docs/adr/0003-technology-stack-and-dependencies.md.
- The backend never runs a shell or an external
  program. It reaches Docker only through the official
  SDK. On the other servers it runs two fixed commands
  that only read. When an administrator asks for it, another
  fixed one installs Docker or Podman with deploy/install.sh,
  on a server that has none. Nothing that a person writes is
  part of them. The shell of an administrator is the only
  other thing that it opens there.
- apps/server/internal/remote is the only package that uses SSH. Do
  not add a command to it without an ADR. See
  docs/adr/0011-several-servers.md.
- Never test the installation of an engine against the
  disposable machine itself: `make install-test` does it on
  servers that it starts. The systems where it works are in
  deploy/install.sh and in apps/server/internal/remote, and a
  test compares them. See docs/adr/0038-install-the-engine.md.
- The private SSH key of the panel, and the passwords of
  SSH, are never returned by the API nor written to the log.
  A password only goes to its own server, address, port and
  user, after checking the fingerprint. See
  docs/adr/0031-password-of-ssh.md.
- The terminal of the server is only for an administrator
  with a session, and the panel writes nothing in it. The
  container that opens it has the whole server: use it for
  nothing else than that terminal and the update of the
  panel. See docs/adr/0032-terminal-of-the-server.md.
- The panel only updates itself when an administrator says
  so, with the script that the image of the new version has.
  Never test it against a panel that somebody uses:
  `make install-test` does it on servers that it starts. See docs/adr/0033-update-the-panel.md.
- A token of Git is encrypted, and it only goes to its
  own provider. An automatic deployment never has access
  to the server. See
  docs/adr/0012-deployments-from-git.md.
- The proxy of a server has the private keys of its
  domains, so it is a container with access to the host.
  A name that the panel had is only for administrators.
  See docs/adr/0013-domains-and-certificates.md.
- A copy of a volume has its secrets. What a person
  writes is an argument of rsync or a file, and never a
  command. A container that copies has one volume at
  most, and with it no key, no network and no folder of the
  server.
  A copy only deletes the folders of its own plan, and a
  restoration that did not end leaves its applications
  stopped. A copy is one archive, and the ones of v1.0.0 are
  still restored. See docs/adr/0014-backups.md and
  docs/adr/0028-one-file-backups.md.
- apps/server/internal/files only reads a volume, with a
  container that has nothing else. It never follows a link,
  and what a person writes is only a path. See
  docs/adr/0029-files-of-the-volumes.md.
- Restarting a server is one fixed sentence that a container
  says to its systemd, and nothing that a person writes is
  part of it. Never test it against the disposable machine
  itself: `make install-test` does it on a server that it
  starts. Only an administrator does it, or a token that an
  administrator created for it. See
  docs/adr/0030-restart-the-server.md and
  docs/adr/0040-more-tools-for-the-agents.md.
- An operation about a server has it in its path, and
  its permission is the one of the user on that server.
  Whoever has no role there gets the answer of a server
  that does not exist.
- A token of the API never changes who enters the panel: an
  operation about users, passwords or tokens has
  SessionOnly. What an operation does goes to the audit
  log, and never with a secret. See
  docs/adr/0016-second-factor-tokens-and-audit.md.
- apps/server/internal/outside opens every connection to an address that
  a person writes, except the ones of a server or a
  destination. Do not use another client for them. A
  secret of a way to notify only goes to its own place.
  See docs/adr/0015-monitoring-and-notifications.md.
- A sandbox has a fixed form: no volume, no path of the
  server, and no network of an application. A token that is
  only for sandboxes sees nothing else. See
  docs/adr/0022-sandboxes.md.
- A tool for agents is an operation of the API, with its
  permission and its audit log. apps/server/internal/mcp does nothing
  by itself, and what accepts access to the server is not a
  tool. One that creates or changes something outside of a
  stack is `apart`: it runs without `host.access`, also for
  an administrator. Deleting a volume is always a tool of its
  own. See docs/adr/0023-agents.md and
  docs/adr/0040-more-tools-for-the-agents.md.
- The panel never extracts nor runs the code that somebody
  uploads. apps/server/internal/source reads it and writes it again,
  and the engine builds it. See
  docs/adr/0024-code-without-git.md.
- Railpack only says how to build some code, in a container
  with nothing of the server, and the panel writes the
  Dockerfile. Its version is fixed with a digest: after
  changing it, run the tests on Docker and on Podman. What
  the panel does not know of its plan is an error. See
  docs/adr/0034-how-to-build.md.
- The panel never updates an image by itself. See
  docs/adr/0021-image-updates.md.
- Docker and Podman have the same rules and the same tests.
  What Podman does in another way is adapted in
  apps/server/internal/docker, and the rest of the code does not know
  it. After changing that package, run its tests on the
  two. See docs/adr/0017-podman.md.
- deploy/install.sh runs as root on servers of other
  people. It looks before it changes anything, never
  touches a firewall, SSH, a Swarm or a Kubernetes, and
  never installs Docker over a cluster. After changing it,
  run `make install-test`. See docs/adr/0026-installer.md.
- The first administrator can only be created in the first
  hour after the panel starts, without a code. See
  docs/adr/0026-installer.md.
- apps/website has no dependencies, and asks nothing from
  other places. Its two languages have the same texts. Its
  pages of privacy and terms are generic contracts, and have
  to stay true: when the panel sends something to the
  project or the website keeps something, change
  apps/website/src/legal.ts. See
  docs/adr/0027-website.md.
- Every operation of the API declares its permission.
  The server enforces the roles, not the interface. See
  docs/adr/0006-security-model.md.
- Never log passwords, tokens, cookies or the values of
  environment variables, or the text of a stack.
- apps/server/internal/compose is the only package that uses the
  parser of Compose files, and it only gives it text. A
  field that is not in its list is an error, and never
  ignored. See docs/adr/0009-docker-compose.md.
- The domains are three fields, the same ones in every form.
  What else the proxy can do is only in the API: do not add
  it to the interface or to the agents without the
  maintainer. The website does not have domains. See
  docs/adr/0039-domains-again.md.
- The catalog is only in the API, as `deprecated`
  operations. Do not bring it back to the interface, the
  agents or the website without the maintainer. See
  docs/adr/0035-without-domains-and-catalog.md.
- The templates of the catalog are in
  apps/server/internal/catalog/templates. They have no access to
  the server, their images have a version, and their
  texts are in the two languages. After changing one,
  install it with `make templates`. See
  docs/adr/0010-application-catalog.md.
- docs/openapi.json is the contract of the API. The
  code produces it, and a test compares them. See
  docs/adr/0005-rest-api-contract.md.
- A client of v1.0.0 works with every version 1.x. Nobody
  edits apps/server/internal/api/testdata/v1.0.0.json: an operation
  that has to change in another way needs a new path. See
  docs/adr/0018-first-stable-version.md.
- Every text of the interface exists in English and in
  Spanish. The texts are in apps/web/src/locales, and a test
  compares the two languages.
- Every page of the panel and of the website looks as
  docs/adr/0036-how-the-interface-looks.md says.
- The interface never shows an error of the API as it
  comes. It translates the code of the error.
- Tests that use a real Docker run only on a disposable
  machine or on a CI runner. See
  docs/adr/0008-testing-strategy-and-ci.md.
- Do not copy code or resources from other projects.
  See docs/adr/0002-license-and-reference-policy.md.

## Architecture

One Go binary serves the REST API and the interface,
which is embedded in it, and stores its data in SQLite.
The interface uses React, TypeScript, Tailwind CSS and
Vite. OpenDeploy is distributed as a Docker image that
mounts the Docker socket of the host.

Each application is in apps: the binary, with the
backend, in apps/server, the interface in apps/web, and
the website of the project in apps/website. What installs
the panel is in deploy. See
docs/adr/0025-repository-layout.md for the layout,
docs/adr/0004-architecture-and-repository-layout.md for
the packages of the backend, and
docs/adr/0007-distribution-as-a-container.md for the
image.

Before opening a pull request, run `make check` and
`make e2e`. They need Go 1.27, a C compiler and Node.js
24 or later, and the second one needs the browser of
Playwright: `npx playwright install chromium` in apps/web.
After changing the operations of the API in
apps/server/internal/api, run `make generate`. After adding
third-party software to the image, run `make notices`.

`make integration` runs the tests that need a real
Docker. It needs ODTEST_DOCKER_HOST, and only runs on a
disposable machine. `make integration-ssh` runs them again
through SSH, as if that Docker were the one of another
server, and `make integration-podman` against a Podman that
they start there. With the same variable, `make e2e` runs also the
end-to-end tests that need Docker. They start a second
server on a port of that machine, ODTEST_SERVER_PORT.
`make templates` installs every template of the catalog,
with about 3 GB of downloads. `make install-test` tests
the script that installs the panel, on servers that it
starts. The Makefile explains them.

`make dev-api` and `make dev-web` run the panel for
development. `make website` checks and writes the website. `make image` builds the Docker image, and
deploy/README.md explains how to run it.

Read docs/adr/README.md before changing code. Record new
decisions there.

## Current Status

Everything in the scope of v0.1.0 to v1.5.0 is
implemented: docs/ROADMAP.md says what is verified and
what is missing. The image is in
ghcr.io/open-layer/opendeploy, and the website in
https://open-layer.github.io/OpenDeploy/. deploy/README.md
explains the installation, and docs/releases.md how to
publish a version.

Do not implement unapproved decisions.
