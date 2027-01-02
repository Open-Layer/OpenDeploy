# 0030 — Restart the server

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked for a way to restart the server itself from the panel. **The details below were decided to do it, and wait for the review of the maintainer.**

## Context

After an update of its system, a server has to restart. Until now a person needs SSH for that. The panel has no way to do it: it reaches Docker through its API, which only knows containers, and on the other servers it runs two fixed commands that only read ([ADR 0011](0011-several-servers.md)).

Whoever controls a Docker with root already has the power of root on its server ([ADR 0006](0006-security-model.md)). So this gives the panel no power that it did not have. What matters is that nothing else can use the way that it opens.

## Options

- **A. A container that asks the systemd of the server.** It has one socket of the server, the one of D-Bus, and says one fixed sentence to `systemd-logind`, the part of systemd that restarts a server. The system stops everything in order. It works in the same way on the server of the panel, on the others, with Docker and with Podman.
- B. A command with SSH, as `reboot`. It would be the first one that changes something. It does not work on the server of the panel, which has no SSH, and it needs root there or `sudo`.
- C. A container with privileges that enters the namespaces of the server and runs `reboot`. It works too, with much more power than what it needs.
- D. Writing in `/proc/sysrq-trigger`. The server restarts at once, without stopping the databases or writing to the disk what is in memory.

## Decision

A.

- The container exists for a moment. It has no network, no capability and no other file of the server, its own files cannot be written, and it cannot get more privileges. It needs the user namespace of the server, and to be out of the profiles of AppArmor and SELinux, because they close that socket.
- **What it says is fixed.** Nothing that a person writes is part of it.
- First it asks whether a program of the server wants to wait, as the updates of the system do. Then the panel does not restart it, and says so. Some versions of systemd would not wait.
- While the panel changes something on that server, as a deployment or a copy, it asks before going on. What is changing is left in the middle.
- **It needs the permission of who manages the servers** (`servers.manage`), which only an administrator has. A token for one server does not have it. The audit log says who did it. It is not a tool for the agents of artificial intelligence. [ADR 0040](0040-more-tools-for-the-agents.md) changed both: the permission is `servers.restart`, and a token can have it when an administrator says so.
- The image is small: Alpine with `dbus-send`. Each server builds it the first time and keeps it, because the server that has to restart can be one without the Internet.
- A server without systemd, and an engine that runs without root, answer that the panel cannot restart them.

## Consequences

- The panel stops with its own server, and comes back with it: it has a restart policy. The containers that do not start always stay stopped, and [the guide of the servers](../servers.md#restart-a-server) says it.
- The first time, the server needs the Internet to build the image.
- The panel answers as soon as the system accepts, and cleans up later: the server ends its programs at once, and with them the answer.
- When the system accepts, the panel does not know whether the server comes back. One of the others appears without connection until it does.
- Nobody can turn a server off from the panel. It could not turn it on again.
- It was tried with Docker on Debian and Ubuntu, and with Podman on Debian. Nobody tried it on a system with SELinux enforcing.

## Supersedes / Superseded by

It adds an operation to [0011](0011-several-servers.md) and to [0006](0006-security-model.md).
