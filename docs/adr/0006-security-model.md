# 0006 — Security model

- Status: Accepted
- Date: 2026-12-26
- Approval: The maintainer approved this decision directly on 2026-12-26, without a decision issue. The maintainer chose the three fixed roles and their permissions.
- Added on 2026-12-27, and waiting for the review of the maintainer: the key of the session, one password check at a time, the indirect ways to the access to the host, the credentials that belong to an address, and the absence of `Strict-Transport-Security`.

## Context

The panel talks to Docker through its socket. Whoever controls that socket can start a container that mounts the disk of the server, so the panel has the power of the root user of the host. A mistake in its access control is a mistake with that power.

The maintainer requires security from the first version, native authentication without external providers, and role-based access control. `AGENTS.md` also requires least privilege, protection of secrets, no unauthorized command execution and protection of the Docker socket.

The audit log, two-factor authentication and API keys belong to v0.8.0 ([ADR 0001](0001-product-scope-and-roadmap.md)).

## Options

**Roles**

- **Three fixed roles.** Simple to explain and to test. Custom roles can be added later on the same permissions.
- **Custom roles from the first version.** More flexible, with more screens and more combinations to test.

**Transport**

- **HTTPS always, with a self-signed certificate by default.** Passwords and session cookies never travel in clear text. The browser warns about the certificate until a trusted one is installed.
- **HTTP by default.** No warning, but anyone on the network path can read passwords and sessions.

**First administrator**

- **One-time setup token.** Only who can read the log of the container can create the first account.
- **Open setup screen.** Whoever reaches the panel first becomes administrator.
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
- There are no default credentials. While the panel has no users, it keeps a setup token in its data directory and writes it to its log on each start. The first administrator is created with it, and then the token is deleted.
- Passwords are stored with Argon2id, with the second cost that RFC 9106 recommends: 64 MiB of memory, 3 passes and 4 threads. They have 12 to 128 characters and no composition rules.
- After 5 failed logins of an account from an address, the next ones have to wait, from 30 seconds up to 15 minutes. An address and an account have higher limits of their own. The answer does not say whether the user exists.
- The panel checks one password at a time. Otherwise many logins at once would try more passwords than these limits, before the first failure counts.
- A command of the binary resets a password from inside the container, to recover access.

**Sessions**

- Sessions live in the database. A session has two halves, each one a random value of 256 bits, and the database only stores their hashes:
  - The token is in a cookie, which is `HttpOnly`, `Secure` and `SameSite=Strict`.
  - The key is in the answer of the login. The interface keeps it in the storage of the browser and sends it in a header, or as a protocol when the request is a WebSocket.
- A request with only one of them is refused, and the log records a cookie that arrives without its key.
- A session ends after 12 hours without use, after 7 days in any case, and on logout. All the sessions of a user end when their password or role changes and when the user is disabled.
- Requests that change something are rejected when they come from another origin. The connection of the terminal checks the origin too.
- A live view, as the events or the logs, is a request that stays open. It asks every 30 seconds whether its session is still valid and still has its permission, and ends when it does not. Each user can have a limited number of them.

**Roles and permissions**

There are three fixed roles. The server enforces them on every request. The interface only hides what a user cannot do.

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| See resources, logs and statistics | Yes | Yes | Yes |
| See the values of environment variables | Yes | Yes | No |
| Create, edit and delete containers, images, volumes and networks | Yes | Yes | No |
| Start, stop, restart and pause containers | Yes | Yes | No |
| Interactive terminal | Yes | Yes | No |
| Options that give access to the host | Yes | No | No |
| Prune | Yes | No | No |
| Registries and their credentials | Yes | No | No |
| Users and roles | Yes | No | No |
| Settings of the system | Yes | No | No |

- The options that give access to the host are: privileged mode, mounting paths of the host (the Docker socket included), the network, PID, IPC and user namespaces of the host, devices, added capabilities and changes to the security profiles. Only an administrator can create or recreate a container that uses any of them.
- What leads to the same place by another way counts too:
  - A volume whose options point to a path or to a device of the host.
  - The volumes and the namespaces of the container of the panel.
  - The namespaces of another container that uses the ones of the host.
  - A volume of another container that has access to the host, because its files can decide what that container does.
  - A new network that reaches the one of the host (macvlan and ipvlan).
- Only an administrator changes the networks of a container with access to the host, or gives an image the name that such a container uses. The container would run that image the next time that something creates it again, as an upgrade of the panel does.
- The panel looks at the final configuration of the container, and not only at the request. So an operator cannot edit a container that already has access to the host, and cannot open a terminal in it.
- The complete description that Docker gives of a container has the values of its environment variables, so it needs the same permission as them.
- A request without a permission declared for it is rejected. A test goes through every operation of the API and fails if one has no permission.
- The last active administrator cannot be deleted, disabled or given another role.

**Secrets**

- The credentials of the registries are encrypted with AES-256-GCM before they are stored. The key is created on the first start and lives in the data directory, readable only by the panel.
- The API never returns a stored credential.
- A stored password belongs to the address of its registry. The encryption includes the address, and another address needs the password again. Otherwise who can edit a registry could send its password to a server of their own.
- Every download of an image uses the credentials of its registry, whoever starts it. An operator can use the images of a private registry, and only an administrator sees or changes the registries.
- The log never contains passwords, tokens, cookies or the values of environment variables.
- The events of Docker reach the panel without the commands that run inside the containers, because a command can hold a secret.

**Command execution**

- The backend never runs a shell or an external program. It reaches Docker only through the official SDK.
- The interactive terminal is the only way to run commands. It runs them inside a container that already exists, and it needs its permission. The log records who opened each terminal and in which container.

**The panel itself**

- The container of the panel runs as a user that is not root, with a read-only file system, without capabilities and without the possibility of gaining privileges ([ADR 0007](0007-distribution-as-a-container.md)).
- The panel refuses to stop, pause, delete, rename or open a terminal in its own container.
- Responses carry a content security policy and the usual protective headers. Requests have limits of size and time.
- `Strict-Transport-Security` is not one of those headers. A browser applies it to every port of a server, so the applications that answer over plain HTTP on other ports would stop working for whoever opened the panel. The panel has no plain HTTP that needs it.

**Until v0.8.0**

- Logins, failed logins, changes of users, terminal sessions, prunes and deletions are written to the log of the container.

## Consequences

- An administrator has the power of root on the server. The role must go only to people who would have that access anyway.
- An operator can run any image and any command inside containers, but cannot reach the host through the options of Docker. A flaw in the kernel or in the container runtime could still allow it.
- An operator can connect containers to any network. A container that offers the API of Docker in a network, without asking who calls, gives the host to all the containers of that network. The panel cannot see that. Such a proxy needs an administrator that trusts every operator.
- The browser shows a warning until the operator installs a trusted certificate. Automatic certificates arrive with the reverse proxy in v0.6.0.
- Who can read the log or the data directory of the panel can take control of it. They are as sensitive as the Docker socket.
- The panel only sees the address of who connects to it. Behind a proxy or a tunnel every login comes from the same address, so the failures of one person can make the others wait. The panel does not trust the headers in which a proxy says another address, because anybody can write them.
- A program that calls the API has to send the two halves of a session. API keys, which are simpler for programs, arrive in v0.8.0.
- If the key in the data directory is lost, the stored credentials of the registries cannot be read and must be entered again.
