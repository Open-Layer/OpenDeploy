# 0032 — Terminal of the server

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to enter the server and run commands, as in the containers. **The details below were decided to do it, and wait for the review of the maintainer.**

## Context

The panel has a terminal for each container. For the server itself, a person needs a client of SSH. Whoever has access to the host through Docker already has the power of root there ([ADR 0006](0006-security-model.md)), so a terminal is another way to use the same power, and an easier one.

## Options

**On the other servers**

- **A. The shell of SSH**, which any client opens, with the user that the panel already has.
- B. The same as on the server of the panel. It would need Docker there, and would give root to a user that is not root.

**On the server of the panel**

- **A. A container that enters the server.** It is the only way with the socket of Docker, which is all that the panel has.
- B. Asking for a user and a password or a key of SSH, also for this server. It is one more thing to configure, and many servers do not listen to their own SSH from a container.

## Decision

A in the two cases.

- **The panel writes nothing in the shell.** It gives what the person types, and returns what the shell says. The two fixed commands of [ADR 0011](0011-several-servers.md) are still the only ones that the panel runs by itself with SSH.
- **On the other servers** it is a shell of SSH in the connection that is open. It works without Docker too.
- **On the server of the panel**, a container with privileges enters the namespaces of the server with `nsenter`, and opens the shell that root has there. With systemd, the shell is a service of the server, so what somebody leaves in the background goes on, as with SSH. The image is only Alpine. The container has no network of its own, ends with the terminal, and ends by itself after a day. The panel deletes the ones that it left when it starts.
- An engine that runs without root cannot do it, and the panel says so.
- **It needs the permission of the access to the host** (`host.access`), which only an administrator has, and a session. No token opens it, and it is not a tool for the agents of artificial intelligence.
- The audit log says who opened it and on which server. **What somebody types is not kept**: it can have passwords.
- A terminal ends when its session ends, or when the person loses the permission.

## Consequences

- Whoever takes the session of an administrator has a shell of root with one click. Before, they needed to create a container for it. The second factor is the best protection.
- The first time, the server of the panel needs the Internet to download the image.
- The commands are in the history of the shell of the server, as with SSH.
- Nobody tried it on a system with SELinux enforcing.

## Supersedes / Superseded by

It adds a way to run commands to [ADR 0006](0006-security-model.md) and to [ADR 0011](0011-several-servers.md).
