# Changelog

All notable changes to this project will be documented in this file.

The format follows [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project follows [Semantic Versioning](https://semver.org/).

## [Unreleased]

## [1.5.0] - 2027-01-02

### Added

- Agents: they also create and change containers, and manage domains, volumes, networks and images. They cannot create or change a container with access to the server. [The guide](docs/agents.md#what-it-can-and-cannot-do) says what each one can do.
- Access tokens: an administrator can let a token that operates restart the server. It is off.

### Changed

- The agents can delete a volume with its data, and read its files, with a token that operates. Deleting a stack or a container still keeps the volumes. A token that already exists can do it after the update.
- API: restarting a server has its own permission, `servers.restart`. Only administrators have it, as before.

## [1.4.0] - 2027-01-02

### Added

- Domains are back, with fewer steps. Write the domain while you create a container, a stack or a deployment of code, and it answers by its name without publishing a port. The first one installs the proxy by itself. HTTPS with Let's Encrypt is a box that you mark when you want it. [The guide](docs/domains.md) explains it.
- The page of a container or a stack has its domains, and **Domains** in the menu has the ones of the whole server.
- API: `stacks.check` says the ports of each service, and a stack can have a domain before its containers exist.

### Changed

- The operations of the domains are not `deprecated` anymore.
- Restarting a server asks with a shorter text.

### Fixed

- A container that changed its name lost its domains.

## [1.3.0] - 2026-12-30

### Added

- Deploy code: choose who builds it. Railpack is new, and builds what the Buildpacks of Heroku do not, as a static site of Vite. The deployments of a stack have the same choice.
- Projects: choose the project while creating a container, a stack or a deployment of code, or create them from the page of the project. Their names start with the one of the project, as `php-mariadb`.
- Containers and stacks: the forms say that a name is taken, and offer the next one that is free. They also say which container already uses a port or a volume.
- The script that installs the panel asks for Docker or Podman when the server has none. `--engine` chooses it without a question.
- Servers: install Docker or Podman on another server that has none, from the form or from its **Dashboard**. Only administrators can do it.

### Changed

- Deploy code: a new form, with GitHub, GitLab, Gitea, a public repository and a file next to each other.
- Code without a Dockerfile starts with Railpack in the form. The stacks that exist keep their way to build, and the API does not change.
- A build says when the code has nothing that starts the application. Before, the container ended right away with an error that nobody understood.
- What a container wrote before it ended is shown without the codes of its colors.
- Every page follows [the same rules](docs/adr/0036-how-the-interface-looks.md): shorter texts, fewer badges and colors, the titles in the same place, and one way to write each date, size and duration.
- Filters and searches are in the address, so a page is the same after loading it again, and it can be shared.
- All of a card or a row opens what it shows, and not only its name.
- Starting, stopping or silencing something shows no message anymore: the page already shows what changed.
- On a phone, the page does not grow when somebody writes in a field.
- The website has fewer boxes, without icons for decoration, and new images.

### Fixed

- Servers: with a user that could not use Docker yet, a Docker installed while the panel was connected stayed as if it was not there.

### Removed

- Domains and Catalog leave the interface, until they have another design. What was installed from the catalog is a stack as any other, and the domains that a server already has still answer. Their operations stay in the API, marked as `deprecated`, and [the guide of the API](docs/api.md#what-only-the-api-has) says how to turn the proxy of a server off.
- Agents: the tools for templates and for domains.
- The installer does not look at the ports 80 and 443 anymore.

## [1.2.0] - 2026-12-29

What was missing after using v1.1.0.

### Added

- Containers and stacks: their page says when the panel looked for newer images, and **Check for updates** looks again.
- Servers: restart the whole server, from its **Dashboard** or from **Servers**. Only administrators can do it.
- Servers: a terminal of the server itself, from its **Dashboard** or from **Servers**. Only administrators can open it.
- Servers: add one with a user and a password, and not only with the key of the panel.
- **Settings** says whether there is a new version of OpenDeploy, and updates the panel with a button. If the new version does not start, the one of before comes back with its data. It works in the panels that the script installed.
- The script that installs the panel also goes back to the version of before when the new one does not start.
- Git: opening an account shows every repository that its token reaches.
- Git: the form says what a token of GitHub needs to see the private repositories, and its link chooses the permissions.

### Changed

- Images with a newer one: without the text at the end of the page. `docs/updates.md` explains the same.
- Backups: a new storage of S3 does not ask for a folder. The ones that have it keep it.
- Shorter texts in the forms of servers, backups and channels.

### Fixed

- Volumes: the list of files moves when it does not fit in the window.
- Containers: saving again at once after a change that failed said that the container did not exist.
- Images with a newer one: the image that the panel builds to make the copies was in the list, as if its registry did not have it.

## [1.1.0] - 2026-12-29

What was missing after using v1.0.0.

### Added

- Volumes: explore their folders, read their text files and download any file. It needs the permission of the terminal, and the audit log says it.
- Containers: a tab **Backup**, with the copies of the container and a new plan for its volumes.
- Containers: a network can be created from the form.
- Projects: a new project has its own network, and the containers that enter the project can connect to it.
- Backups: a storage of S3 accepts additional flags, with the names of rclone.
- The version of OpenDeploy is next to its name, and at `GET /api/v1/version`.
- Website: requirements and compatibility, pages of support, privacy and terms, more images of the panel, and a button with the stars of the project.
- The end-to-end tests can run with the engines of Firefox and Safari.

### Changed

- Backups: each copy is one compressed file, `backup.tar.gz`, in every destination. The copies of v1.0.0 can still be restored. A copy uses all its space now, because it does not share files with the one of before.
- Backups: the schedule is a line of cron, in UTC. The plans of v1.0.0 go on at their time until somebody saves them.
- Stacks: the variables are hidden until somebody shows them, in a large editor.
- Ports in use: the columns have another order.
- **Ways to notify** are **Channels**.
- Shorter texts in many forms.

### Removed

- Backups: the limit of speed and the choice of compression. The API still accepts their fields, and they do nothing.

### Fixed

- Git: an account of GitHub shows every repository that its token reads, also the ones of its organizations. Only the first ones were there.
- Notifications: the form of the email has the password of the server.
- Containers: the form to edit one closed by itself, sometimes, while the panel made the change.
- The forms to install an application, to deploy a repository and to create a container always take the person to the field that the server refused. Sometimes they did not.
- The pages show the changes also on a server where something happens all the time. They waited for a quiet moment.
- A domain said for a moment that its certificate failed when somebody added or changed another one: the proxy starts again what it was asking for.

## [1.0.0] - 2026-12-28

The first version that is published. The ones before only existed as source code.

### Added

- Architecture decision records for the scope, the license, the stack, the architecture, the API, the security model, the distribution and the tests.
- Apache 2.0 license.
- Roadmap and progress checklist, in `docs/ROADMAP.md`.
- Skeleton of the panel: one binary that serves the API and the embedded interface over HTTPS, with a certificate that it creates.
- SQLite database with versioned migrations. The panel copies the database before an upgrade changes it.
- API contract in `docs/openapi.json`, produced by the code together with the TypeScript types of the interface.
- Interface with a side menu, whose groups a person can close, light and dark themes, English and Spanish, and a layout for phones.
- A script that installs the panel with one command, and updates it. It looks at the server first: Docker, Podman, Kubernetes, a Swarm and the ports. It installs Docker only when there is no engine, and never over a cluster.
- Images for `amd64` and `arm64` in `ghcr.io/open-layer/opendeploy`.
- Website in English and Spanish, at https://open-layer.github.io/OpenDeploy/.
- Docker image and `deploy/compose.yaml`, with the installation guide in `deploy/README.md`.
- CI jobs for the binary, the interface and the image.
- First-run setup: the first page creates the first administrator, with an email and a password. It closes one hour after the panel starts, and a restart opens it again.
- Native authentication: passwords stored with Argon2id, sessions that other applications of the same server cannot use, and waits after repeated failed logins.
- Users and three fixed roles: administrator, operator and viewer. The server checks the permission of every operation.
- Settings of each user: name, language, theme and password. The language and the theme follow the user to every browser.
- The user is an email. The notifications by email go to the users that somebody chooses, and each one receives what it can see. The users of before keep their name until somebody writes their address.
- `opendeploy admin reset-password`, to recover the access of a user from the server.
- End-to-end tests in a real browser, on a computer and on a phone.
- Dashboard: the processor, the memory and the storage of the server in real time, and the counts of the resources of Docker.
- System: information about Docker Engine, its disk usage, its events in real time, and the cleanup of unused resources for administrators.
- Containers: create, edit, start, stop, restart, pause and delete them, with their environment variables, ports, volumes, networks and limits. A change that does not work brings the previous container back.
- Logs, statistics and an interactive terminal of each container, in real time.
- The list of containers says how much processor and memory each one uses, and can put first the ones that use more.
- The options that give a container access to the server are only for administrators, and the panel does not change its own container.
- Images: download them with their progress, inspect them, give them more names and delete them.
- Volumes and networks: create, inspect and delete them, and connect containers to networks.
- Projects: groups of stacks and containers of a server, with how they are. The lists of stacks and containers can show only the ones of a project.
- Ports in use: which ports of each server the containers publish or ask for, and which containers cannot run at the same time because of one.
- Outdated images: once a day the panel asks the registries whether an image has a newer one with the same name, says which containers and stacks use the old one, and updates them when a person says so. An alert can say it too.
- Sandboxes: containers to try code, for people and for agents of artificial intelligence. They have limits, end by themselves and do not reach the applications. An access token can be only for them.
- Agents of artificial intelligence: programs as Claude Code, Codex, Visual Studio Code and Cursor deploy, look at and try code with the panel, which speaks the Model Context Protocol at `/mcp`. An agent does what its access token allows, and the audit log says it. Guide in `docs/agents.md`.
- Code without Git: a `.zip` or a `.tar.gz` with the code of an application is built and deployed as a repository, with its versions to go back to. An agent uploads the files that it wrote, and then only the ones that change.
- Registries: public and private ones, with credentials that are stored encrypted and a test of the connection.
- Documentation of the API in a page of the panel, which also serves its contract at `/api/v1/openapi.json`.
- Integration tests against a real Docker Engine.
- Guide to upgrade the panel, back up its data, restore it and go back to the previous version, in `deploy/README.md`.
- Release workflow that builds, installs and publishes the images, with its guide in `docs/releases.md`.
- Stacks: applications of several containers that a Compose file describes. The panel creates, updates, starts, stops and deletes them, and shows how each deployment goes. Deleting one keeps its volumes, unless the person asks to delete them too.
- An editor for the Compose file and its variables, which marks the fields that are wrong, and a review that says what a deployment does before it changes anything.
- When a new container of a stack does not start, the previous one comes back. The panel keeps the version that was deployed before.
- The projects that `docker compose` created are in the list of stacks. The panel starts and stops them, and imports them with their data.
- Guide of the stacks, in `docs/stacks.md`: what each role can do, and which fields of a Compose file work.
- Sharing the processes or the memory of a container with access to the server, and writing the labels of a stack by hand, are only for administrators.
- Deleting a container with access to the server, by itself or with its stack, is only for administrators.
- A small Compose file cannot use all the memory or the processor of the server: there are limits for the names of the fields and for the default values of the variables, and only two files are read at the same time.
- A viewer does not see why Docker could not start a container, because the reason can have its command.
- Catalog: ten applications that a person installs as a stack in one step: Adminer, Gitea, Grafana, MariaDB, Metabase, PostgreSQL, Umami, Uptime Kuma, Valkey and WordPress. The form has an answer for everything: a free port, new passwords and who can reach the application.
- Templates of the users of the panel: an administrator writes them, copies them from another one or takes them from a stack. Any Compose file is a template, and its variables are the questions of the form.
- A stack says what to do after its installation, and has a button to open its application.
- A template that has access to the server says it before it is installed, and an administrator has to confirm it. The review of a stack says it too.
- Guide of the catalog, in `docs/catalog.md`: what each role can do, and how to write a template.
- Several servers: the panel manages the Docker of other servers, which it enters with SSH. A form adds one: it shows the key of the panel, tests the connection, and says whether the server has Docker. Nothing is installed on them.
- A page with all the servers: whether each one is connected, its processor, memory and disk, and how many containers run or have a problem.
- A role for each server. Who is an operator on one can be a viewer on another, and does not know that the rest exist. The administrators are of the whole panel. The users of before keep their role on the server of the panel.
- A registry is for every server, or only for one.
- A deployment that loses the connection with its server waits up to one minute for it, and goes on.
- Guide of the servers, in `docs/servers.md`.
- Deployments from Git: the panel takes a repository of GitHub, GitLab or Gitea, builds its image and runs it as a stack. It uses the Dockerfile or the Compose file of the repository. Without them, it builds with Buildpacks. The form looks inside of the repository and fills itself.
- Accounts of Git, with an access token that is stored encrypted. A public repository of GitHub, GitLab or Codeberg needs none.
- The history of the deployments of a repository: the commit of each one, who started it, what its build wrote while it runs and afterwards, and a button to go back to it.
- Automatic deployment: the panel creates the webhook in the provider, or says what to write there, and a push to the branch deploys it. It never gives access to the server, and never makes a stack use the networks or the volumes of other applications.
- The panel asks an administrator before it deploys a file of a repository that gives access to the server, and builds that image without anything that the server already had.
- A deployment that is building can be stopped.
- Guide of the deployments from Git, in `docs/git.md`.
- Domains: a stack or a container answers with a name and HTTPS, without opening its port on the server. An administrator turns on the proxy of each server with one button, and the panel installs and configures Caddy.
- Certificates from Let's Encrypt, or from another authority that speaks ACME, which renew themselves. When one does not come, the panel says why and what to do. People can also bring their own, whose keys are stored encrypted.
- A domain can send to another one, as `www.example.com` to `example.com`, and the panel can have its own.
- Guide of the domains, in `docs/domains.md`.
- Backups: plans that copy some volumes, a stack, the whole server or the panel, by hand or every hour, day, week or month. rsync does it, in one container for each volume, which only exist while a copy runs.
- Destinations of the copies: another server with SSH, a server of rsync, a folder of the server, or a storage that speaks S3. The panel tests each one, and says whether it keeps the owner of the files.
- Each copy with rsync is a complete folder, and what did not change uses no more space. The applications only stop while the last changes are copied.
- Restoration of the volumes, in their place or in new ones, and of the stack that had them. Another panel can search for the copies of one that was lost, and nothing is copied from a new server until an administrator says that its data is there.
- Guide of the backups, in `docs/backups.md`.
- Second factor: a user can ask for a code of an application in each login, and has ten codes to recover the access. An administrator, or a command on the server, turns off the one of whoever lost everything.
- Access tokens, for the programs that use the API: each one can do the same as its user or less, on every server or on one, until the date that the user chooses. None of them can change who enters the panel.
- Audit log: what each person and each token did, and what the panel refused, for one year. An administrator filters it and downloads it as CSV.
- Guide of the second factor, the tokens and the audit log, in `docs/access.md`.
- History of the processor, the memory and the storage of each server, and of the processor and the memory of each container: the last hour, day and 30 days.
- Alerts, which work without configuration: a server that is busy, full or does not answer, a container that stops by itself or does not work, a backup or a deployment that failed, a health check that fails and a certificate that is about to end. An administrator chooses which ones there are, and an operator silences one.
- Health checks: the panel visits a page or a port, and says how much it worked and how long it took to answer.
- Notifications: the alerts arrive by email, in a chat of Telegram or in a webhook with a signature. Each way has its own alerts, servers and language, and a test. What does not go out is sent again.
- Guide of the monitoring and the notifications, in `docs/monitoring.md`.
- Podman: a server can have it in the place of Docker, with root or without it. The panel detects it, and everything works in the same way: containers, images, stacks, deployments from Git, domains, backups and history.
- Pods: a server with Podman has a page with them. The panel starts, stops, restarts and deletes them.
- The panel itself runs on Podman, with or without root: `deploy/opendeploy.container` is its unit of systemd, and `deploy/README.md` says how to install it, upgrade it and back it up.
- Guide of Podman, in `docs/podman.md`: how to add a server, and what is different from Docker.
- Only an administrator can stop, restart or pause the container of a copy that runs. A restoration that somebody cuts leaves its applications stopped.
- A copy to a storage of S3 fails when the archive of a volume is not complete. Before, Docker could cut it without a word when a file became smaller.
- The licenses of the third-party software in the image, in `THIRD_PARTY_NOTICES.txt` and inside the image.
- The API is stable from v1.0.0: a program that works with it works with every version 1.x. A test compares the contract with the first one. See `docs/adr/0018-first-stable-version.md`.
- Guide of the API, in `docs/api.md`, the first steps with the panel, in `docs/first-steps.md`, and the record of the security audit, in `docs/security-audit.md`.

### Changed

These changes break a program that used the API of an earlier version from the source code:

- The moments end in `At`, as `createdAt` and `finishedAt`, and were `created` and `endedAt`. The one of a line of a log, an event or a point of a series is `at`, and was `time`.
- `engineState` says how the engine of a server is, and `resources` has the counts of the dashboard. Both were `docker`.
- The codes of the errors of the engine start with `engine.`, and not with `docker.`.

What people notice:

- The interface downloads first the page that somebody opens, and only one language. The login needs 140 kB, and it was 260 kB.
- A container with access to the server only starts from an image that nobody else could have left there. The panel downloads the others again.
- Who does not have access to the server cannot share the network of a container that has it, nor delete the volumes of the panel.

### Security

An audit of the whole panel, before v1.0.0, found and corrected 14 problems. The first one is of a high severity, and nobody could install a version with it from a release. `docs/security-audit.md` has all of them, and what the panel accepts.

- A container could get the labels of the stack of others, from an image that somebody changed while it was created.
- A terminal and a stream end when their user loses the permission, and not only the session.
- The audit log only has what the panel knows, so a stranger cannot write in it.
- The secret of a webhook does not go to the log of the panel.
