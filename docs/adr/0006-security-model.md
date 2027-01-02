# 0006 — Security model

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue. The maintainer chose the three fixed roles and their permissions.
- Added on 2026-12-27, and approved by the maintainer directly on the same day, without a decision issue: the key of the session, one password check at a time, the indirect ways to the access to the host, the credentials that belong to an address, the absence of `Strict-Transport-Security`, and what a review of the security changed: what is unknown counts as access to the host, the ranges of addresses of the networks, what a viewer does not see, and the limits by network.
- Changed on 2026-12-27 by the maintainer directly, without a decision issue: the first administrator is created without a setup token.
- Added on 2026-12-27 with the stacks of [ADR 0009](0009-docker-compose.md), and approved by the maintainer directly on the same day, without a decision issue: the processes and the memory shared with a container that has access to the host, the labels of a stack, and the start error that a viewer does not see.
- Changed on 2026-12-27 by the maintainer directly, without a decision issue: only an administrator deletes a container that has access to the host.
- Added on 2026-12-27 with the catalog of [ADR 0010](0010-application-catalog.md), whose permissions the maintainer approved directly on the same day: only an administrator changes the templates, and a viewer does not see their files.
- Added on 2026-12-28 with the several servers of [ADR 0011](0011-several-servers.md), which the maintainer approved directly on the same day: a role for each server, the SSH key of the panel, the two commands that only read on the other servers, and the permission to manage servers.
- Added on 2026-12-28 with the deployments from Git of [ADR 0012](0012-deployments-from-git.md): the accounts of Git, the builds, and the webhooks, which are the only requests without a session that change something. **This part waits for the review of the maintainer.**
- Added on 2026-12-28 with the domains of [ADR 0013](0013-domains-and-certificates.md): the proxy, the permission to manage domains, and the names of the panel. **This part waits for the review of the maintainer.**
- Added on 2026-12-28 with the backups of [ADR 0014](0014-backups.md): the containers that copy, the destinations, and the permissions to manage both. **This part waits for the review of the maintainer.**
- Added on 2026-12-28 with the second factor, the access tokens and the audit log of [ADR 0016](0016-second-factor-tokens-and-audit.md): how each one works, and the permission to read the audit log. **This part waits for the review of the maintainer.**
- Added on 2026-12-28 with the monitoring of [ADR 0015](0015-monitoring-and-notifications.md): the addresses that the panel visits, the secrets of the ways to notify, and the permissions to manage both. **This part waits for the review of the maintainer.**
- Added on 2026-12-28 with [the audit of v1.0.0](../security-audit.md): the network shared with a container that has access to the host, the images and the labels of a new container, the volumes of the panel, the log of a build, the limit of the current password from any address, the streams that end when a permission does, and what a build can ask the server for. **This part waits for the review of the maintainer.**
- Changed on 2026-12-28 with the installer of [ADR 0026](0026-installer.md): a new panel can be on the Internet, as the maintainer asked, and the first administrator can only be created during the first hour. **That limit waits for the review of the maintainer.**
- Added on 2026-12-29 with what the maintainer asked for v1.2.0: the terminal of the server ([ADR 0032](0032-terminal-of-the-server.md)), the passwords of SSH ([ADR 0031](0031-password-of-ssh.md)) and the update of the panel ([ADR 0033](0033-update-the-panel.md)). The maintainer approved the details of the update the same day. **The ones of the terminal and the passwords wait for the review of the maintainer.**

## Context

The panel talks to Docker through its socket. Whoever controls that socket can start a container that mounts the disk of the server, so the panel has the power of the root user of the host. A mistake in its access control is a mistake with that power.

The maintainer requires security from the first version, native authentication without external providers, and role-based access control. `AGENTS.md` also requires least privilege, protection of secrets, no unauthorized command execution and protection of the Docker socket.

The audit log, two-factor authentication and API keys arrived with v0.8.0 ([ADR 0016](0016-second-factor-tokens-and-audit.md)).

## Options

**Roles**

- **Three fixed roles.** Simple to explain and to test. Custom roles can be added later on the same permissions.
- **Custom roles from the first version.** More flexible, with more screens and more combinations to test.

**Transport**

- **HTTPS always, with a self-signed certificate by default.** Passwords and session cookies never travel in clear text. The browser warns about the certificate until a trusted one is installed.
- **HTTP by default.** No warning, but anyone on the network path can read passwords and sessions.

**First administrator**

- **One-time setup token.** Only who can read the log of the container can create the first account. It adds a step on the server that is hard to understand, for something that happens once.
- **Open setup screen.** The first page asks for an email and a password, and nothing else. Whoever reaches the panel first becomes administrator.
- **Default password.** Many installations would keep it.

**What identifies a session**

- **A cookie.** Scripts cannot read it. But a browser sends it to every port of a server, and an operator can publish an application on another port, which would receive the session of an administrator that opens it.
- **A token that the page keeps.** A browser keeps the data of each port apart. But a script that manages to run in the panel can take the token away, and use it from anywhere.
- **Both, and neither works alone.** It needs a header in each request of the interface.

## Decision

**Transport**

- The panel serves HTTPS on port 9700. On the first start it creates a self-signed certificate in its data directory. The operator can provide a certificate of their own.
- Plain HTTP exists only as an explicit option, for a reverse proxy that terminates TLS on the same host. It is never the default.

**Authentication**

- Accounts are local: a user name and a password. There are no external identity providers.
- There are no default credentials. While the panel has no users, its first page creates the first administrator. The database accepts only one, also when several requests arrive together, and from then on the setup is closed. It also closes one hour after the panel starts, and starting it again opens it for another hour ([ADR 0026](0026-installer.md)). The log warns on each start while the panel has no users.
- Passwords are stored with Argon2id, with the second cost that RFC 9106 recommends: 64 MiB of memory, 3 passes and 4 threads. They have 12 to 128 characters and no composition rules.
- After 5 failed logins of an account from an address, the next ones have to wait, from 30 seconds up to 15 minutes. An address and an account have higher limits of their own. For IPv6, an address is its network of 64 bits, because whoever has one address of it has them all. The answer does not say whether the user exists. The operations of a session that ask for the current password have one limit for each user, from any address.
- The panel checks one password at a time. Otherwise many logins at once would try more passwords than these limits, before the first failure counts.
- A command of the binary resets a password from inside the container, to recover access.

**Sessions**

- Sessions live in the database. A session has two halves, each one a random value of 256 bits, and the database only stores their hashes:
  - The token is in a cookie, which is `HttpOnly`, `Secure` and `SameSite=Strict`.
  - The key is in the answer of the login. The interface keeps it in the storage of the browser and sends it in a header, or as a protocol when the request is a WebSocket.
- A request with only one of them is refused, and the log records a cookie that arrives without its key.
- A session ends after 12 hours without use, after 7 days in any case, and on logout. All the sessions of a user end when their password or role changes and when the user is disabled. A login that was in progress then does not start one: the session is only stored while the password is still the one that was checked.
- Requests that change something are rejected when they come from another origin. The connection of the terminal checks the origin too.
- A live view, as the events or the logs, is a request that stays open. It asks every 30 seconds whether its session is still valid and still has its permission, and ends when it does not, whatever the client does. Each user can have a limited number of them.

**Second factor and access tokens**

- A user can turn on a second factor: a login then needs the password and a code of an application, or one of the ten codes to recover the access. A code works once. The secret is encrypted with the key of the data directory, and the database only stores the hashes of the ten codes.
- The wrong codes of a user count together, from any address. After 5 of them, the next ones have to wait, as the failed logins do. Whoever does not know the password never gets to this step.
- A program enters with a token of a user, of 256 random bits, in the header `Authorization`. The database only stores its hash. It does what its user can, or less, and it stops working at once when the user is disabled or loses the role.
- A token never changes who enters the panel. The operations about users, passwords, second factors, sessions and tokens need a session, and a test calls each one of them with a token.
- A token for one server does not have the permissions about the whole panel, also in a path that has its server. A test calls each one of those operations with it. The only exception is restarting that server, when an administrator says so while creating the token ([ADR 0040](0040-more-tools-for-the-agents.md)).
- A new password that somebody else gives to a user deletes its tokens and ends its sessions.

**Roles and permissions**

There are three fixed roles. The server enforces them on every request. The interface only hides what a user cannot do.

An administrator is one of the whole panel. An operator or a viewer is one of a server: each user has a role on each server, or none ([ADR 0011](0011-several-servers.md)). In the rest of this document, the host is the one of the server that the request is about.

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| See resources, logs and statistics | Yes | Yes | Yes |
| See the values of environment variables, and the others that can be secrets | Yes | Yes | No |
| Create, edit and delete containers, images, volumes and networks | Yes | Yes | No |
| Start, stop, restart and pause containers | Yes | Yes | No |
| Interactive terminal, and the files of the volumes ([ADR 0029](0029-files-of-the-volumes.md)) | Yes | Yes | No |
| Sandboxes | Yes | Yes | No |
| Domains and certificates of the applications | Yes | Yes | No |
| The proxy of a server, and a domain for the panel or for an application with access to the host | Yes | No | No |
| Backups of the applications, and their restoration | Yes | Yes | No |
| Destinations of the backups. Backups of the whole server, of the panel, or of a volume of a container with access to the host | Yes | No | No |
| Health checks, and silence an alert | Yes | Yes | No |
| A health check of an address of a private network | Yes | No | No |
| Options that give access to the host | Yes | No | No |
| Edit, delete or open a terminal in a container with access to the host | Yes | No | No |
| Prune | Yes | No | No |
| Registries and their credentials | Yes | No | No |
| Ways to notify, and which alerts there are | Yes | No | No |
| Create, edit and delete templates of the catalog | Yes | No | No |
| Users and roles | Yes | No | No |
| Read the audit log | Yes | No | No |
| Add, edit and delete servers | Yes | No | No |
| Restart a server ([ADR 0030](0030-restart-the-server.md)) | Yes | No | No |
| Accounts of Git and their tokens | Yes | No | No |
| Settings of the system | Yes | No | No |

- The permission of an operation about a server is the one that the user has on that server. To whoever has no role there, the panel answers that the server does not exist, before it looks at anything else. A test calls every one of those operations with a user of another server.
- A user of one server does not see the names, the number or the state of the others.
- The options that give access to the host are: privileged mode, mounting paths of the host (the Docker socket included), the network, PID, IPC and user namespaces of the host, devices, added capabilities and changes to the security profiles. Only an administrator can create or recreate a container that uses any of them.
- What leads to the same place by another way counts too:
  - A volume that is, or could be, a path or a device of the host. The local driver gives its options to `mount`, and with `bind` the kernel ignores the type of the file system. So only the options that are known to be safe are free: a size, memory, and a folder of another server. The options of any other driver count as access.
  - The volumes and the namespaces of the container of the panel, and the volumes of its builds ([ADR 0012](0012-deployments-from-git.md)). What somebody leaves in one is part of the next image, also when no container uses it now.
  - The namespaces of another container that uses the ones of the host, or of one that the panel cannot identify, because it does not exist or only its name is known. Docker receives the identifier of the other container, because a name can pass to another one.
  - The processes, the memory or the network of another container that has access to the host. Who sees the processes of a container opens its files through them, and with them the paths of the host that it mounts. Who shares its network reaches what it only shows to itself, and reads what others tell it.
  - A volume of another container that has access to the host, or that shares the processes, the memory or the network of one, because its files can decide what that container does.
  - The labels that say which stack a container, a network or a volume belongs to. With them, somebody could put a volume of their own in the place of the one of a stack that has access to the host. Only the panel and an administrator write them, and the ones that come inside an image do not count.
  - A new network that reaches the one of the host (macvlan and ipvlan).
  - A range of addresses that somebody chooses for a new network. The host sends to that network what it had for those addresses, as the questions to its DNS server. Without a range, Docker chooses one that the host does not use.
- Only an administrator changes the networks of a container with access to the host, or gives an image the name that such a container uses, with a tag or with a download. The container would run that image the next time that something creates it again, as an upgrade of the panel does.
- A container with access to the host only starts from an image that nobody else could have left there with that name: one that an administrator downloaded since the panel started, one whose name such a container already protects, or one with its identifier. The panel downloads the others again. In a stack, `pull_policy: never` says that the one of the server is good.
- The panel looks at a new container before it starts. One with a label that says whose it is, and that nobody asked for, is deleted: its image got the name after the panel looked at it.
- An image that the panel builds for a container with access to the host starts from nothing that the server already has. When the file that asks for that access comes from a repository, an administrator has to accept it for that commit ([ADR 0012](0012-deployments-from-git.md)).
- The proxy of a server counts as a container with access to the host, with its volume and its network namespace. It has the private keys of all the domains ([ADR 0013](0013-domains-and-certificates.md)).
- A name that the panel has, or had, is only for administrators on every server. The browsers keep the session of the panel for that name, and send it to whoever has it.
- The containers of a backup count as ones with access to the host while they exist: they reach the destination, and they can read the files of any user. Whoever writes in a volume could make an rsync follow a link out of it. So each volume has its own container, with no other volume, no folder of the server and no file with a key, and they have a network where nobody else is. They never have the socket of Docker, nor the volumes of the panel and of its proxy ([ADR 0014](0014-backups.md)).
- Podman gives in more ways what is of the server, to a container and to the build of a Dockerfile. They need the same permission ([ADR 0017](0017-podman.md)).
- What the panel does not know counts as access to the host. An unknown option, driver or container is never a reason to allow something.
- The panel looks at the final configuration of the container, and not only at the request. So an operator cannot edit a container that already has access to the host, and cannot open a terminal in it.
- Only an administrator deletes a container with access to the host. While it exists, it protects its volumes and the name of its image. Without it, an operator could change them, and wait for an administrator to create the container again: it would run with what the operator left. So the same rule covers every way in which such a container goes:
  - Deleting it, by itself or with its stack. A stack with one of them stays complete: the panel looks at all its containers before it deletes the first one.
  - Deploying a stack without the service that has it, or with fewer containers of it.
  - Stopping or killing one that Docker deletes when it ends, as the ones of `docker run --rm`.
- The complete description that Docker gives of a container has the values of its environment variables, so it needs the same permission as them.
- People also write passwords in other places. Without that permission, a user does not see the commands and the entry points, the values of the labels, or the options of the volumes and the networks that are not known to have none. The reason why Docker could not start a container repeats its command, so it is hidden too. So are the file of a template, which somebody may have written with a password, and what a stack says to do after its installation.
- The file and the variables of a stack are plain text ([ADR 0009](0009-docker-compose.md)), and seeing or deploying them needs that permission.
- The log of the panel says who logs in and from where, so it needs the permission over the users. The one of the proxy has the addresses that the visitors of every application open, so it needs the permission over the domains. The logs of the other containers need nothing more: a program that writes a password in its log shows it to every user of the panel.
- The names that a request gives reach the API of Docker in the path of a request. The panel refuses the ones that would leave their place in it, as `../containers/web` in the place of an image.
- A request without a permission declared for it is rejected. A test goes through every operation of the API and fails if one has no permission.
- The last active administrator cannot be deleted, disabled or given another role.

**Secrets**

- The credentials of the registries are encrypted with AES-256-GCM before they are stored. The key is created on the first start and lives in the data directory, readable only by the panel.
- The API never returns a stored credential.
- The panel finds the registry of an image with the same rules as Docker. With others, it could give Docker the password of one registry for an image of another.
- A stored password belongs to the address of its registry. The encryption includes the address, and another address needs the password again. Otherwise who can edit a registry could send its password to a server of their own.
- Every download of an image uses the credentials of its registry, whoever starts it. An operator can use the images of a private registry, and only an administrator sees or changes the registries.
- The SSH key of the panel for the other servers has the same protection as the credentials of the registries. The API returns only its public half, and the log has none.
- The tokens of Git have the same protection. Each one belongs to its provider and its address, and it only goes there, also when the provider sends the panel to another host. The secrets of the webhooks are encrypted too. Whoever can deploy a stack sees the one of that stack, to write it in the provider.
- The private keys of the certificates that people bring are encrypted in the same way, and the API never returns them. The proxy of the server has them without encryption, in its memory.
- The keys and the passwords of the destinations of the backups are encrypted too, and each one only goes to its own address: whoever changes the address has to write the password again. The copies are not encrypted, by decision of the maintainer.
- The password of a server of email, the token of a bot and the key of a webhook are encrypted, and each one only goes to its own place: another server, user or address needs it again. A password never goes through a connection without encryption. An address of a webhook can have a secret too, so only who manages them sees it.
- A registry is used on every server, or only on one, and Docker receives its password only there. One whose address is the server itself, as `localhost`, is always of one server. Otherwise an operator of another one could listen at that address and receive the password.
- The log never contains passwords, tokens, cookies, the SSH key or the values of environment variables.
- The events of Docker reach the panel without the commands that run inside the containers, because a command can hold a secret.

**Command execution**

- The backend never runs a shell or an external program. It reaches Docker only through the official SDK. With Podman, seven requests to its own API are the exception ([ADR 0017](0017-podman.md)).
- On the other servers it runs two commands with a fixed text, which only read: one says what the system is and whether it has Docker, and the other one how much processor, memory and disk it uses. Nothing that a person writes is part of them. One package has them, and a test fails if another one uses SSH or runs programs.
- To restart a server, a container says one fixed sentence to its systemd, and has nothing else of the server ([ADR 0030](0030-restart-the-server.md)).
- The interactive terminal is the only way to run commands that a person writes. The one of a container runs them inside a container that already exists, and it needs its permission. The one of the server runs them on the server itself, and it needs the permission of the access to the host and a session ([ADR 0032](0032-terminal-of-the-server.md)). The log records who opened each terminal and where, and never what they typed.
- To update the panel, a container gives the script of the new version to the shell of the server. Only the number of the version and the language are its arguments ([ADR 0033](0033-update-the-panel.md)).

**The other servers**

- The panel keeps the fingerprint of each server from the first time. If it is another one later, the panel does not connect, and an administrator decides.
- If a server refuses the key or the password, the panel does not try again by itself.
- A password of SSH is encrypted, and it only goes to its own server, address, port and user, after checking the fingerprint ([ADR 0031](0031-password-of-ssh.md)).
- What a server says is never trusted. It has limits of size and time, and it only counts for that server.

**The addresses that people write**

- The panel visits the address of a health check and of a webhook, and speaks with the server of email, from its own server. It never opens a connection to that server itself through `127.0.0.1`, to a link-local address, to the ones where cloud providers give credentials, or to its own port. It checks the address of each connection when it opens it, also after a redirection.
- Only an administrator writes an address of a private network. That lets the panel visit that name, and not the places where its page sends it. An operator who changes one of those health checks can change when it is visited, and not what it looks for.
- A health check says whether the page works, its status and how long it took. Nobody sees what the page answered, and the query of its address needs the permission to change it.

**The panel itself**

- The container of the panel runs as a user that is not root, with a read-only file system, without capabilities and without the possibility of gaining privileges ([ADR 0007](0007-distribution-as-a-container.md)).
- The panel refuses to stop, pause, delete, rename or open a terminal in its own container.
- Responses carry a content security policy and the usual protective headers. Requests have limits of size and time.
- `Strict-Transport-Security` is not one of those headers. A browser applies it to every port of a server, so the applications that answer over plain HTTP on other ports would stop working for whoever opened the panel. The panel has no plain HTTP that needs it.

**Audit log**

- The database has who did each operation that changes something, the logins, the terminals, and what the panel refused, for one year. A test fails when an operation that changes something is not there, or when it says something that is not in the list of what an entry can have.
- An entry never has a password, a token, the value of a variable or the text of a file. A login with a name that does not exist does not say the name, because people write their password there by mistake.
- What somebody can repeat without permission is counted together, with a session or without it, so nobody fills the disk with it.
- The log of the container still has the security events.

## Consequences

- An administrator has the power of root on the server of the panel, and on every other server that it manages. The role must go only to people who would have that access anyway.
- An operator can run any image and any command inside containers, but cannot reach the host through the options of Docker. A flaw in the kernel or in the container runtime could still allow it.
- An operator can make the engine ask for an address from the server itself, with the instruction `ADD` of a Dockerfile, or of an image that it starts from. What listens only at `127.0.0.1` without a password is not protected from who can build. [The audit of v1.0.0](../security-audit.md#what-the-panel-accepts) explains why the panel does not try to prevent it.
- An operator can connect containers to any network. A container that offers the API of Docker in a network, without asking who calls, gives the host to all the containers of that network. The panel cannot see that. Such a proxy needs an administrator that trusts every operator.
- The browser shows a warning until the operator installs a trusted certificate. Automatic certificates arrive with the reverse proxy in v0.6.0.
- Until the first administrator exists, whoever reaches the panel can become it, and has the power of root on the server. The installer, the guide and the website ask to create the administrator as soon as the panel starts, and that page closes in one hour. `--bind 127.0.0.1` installs a panel that only answers on the server itself.
- Who can read the data directory of the panel, or one of its backups, can take control of it and enter all its servers. It is as sensitive as the Docker socket of all of them.
- The panel only sees the address of who connects to it. Behind a proxy or a tunnel every login comes from the same address, so the failures of one person can make the others wait. The panel does not trust the headers in which a proxy says another address, because anybody can write them.
- Whoever has a token has what it can do, until it ends or somebody deletes it. The one of an administrator without a limit has the power of root on every server.
- Whoever has root on the server of the panel can change its database, and the audit log with it. The log of the container can go to another server.
- If the key in the data directory is lost, the stored credentials of the registries cannot be read and must be entered again. The users with a second factor need one of their codes to recover the access, or an administrator. The next deployment of each stack creates its containers again, because their fingerprints come from that key. The panel creates another SSH key, and each server needs its line.
- Once an administrator deletes a container with access to the host, nothing protects its volumes and the name of its image. Whoever creates it again checks them first, or uses new ones.
- A container that Docker deletes when it ends can also end by itself, or because of another one whose processes it shares. The panel cannot prevent that, so a container with access to the host should not be one of those if its volumes matter.
