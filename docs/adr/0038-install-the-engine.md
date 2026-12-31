# 0038 — Choose the engine, and install it on another server

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked that the script that installs the panel asks for Docker or Podman, and that the panel installs one of them on a server that has none. The maintainer approved how it works after reading it. The maintainer approved directly on 2026-12-30, without a decision issue, the details that only appeared while building it.

## Context

[The script](0026-installer.md) installed Docker on a server without an engine, without asking. And the panel only said to install one on [another server](0011-several-servers.md): that needed changes in the system of the server, which the panel never made.

## Options

**Who installs it on another server**

- **A. The script of the project, which the panel says to the server through SSH.** It is the same one that installs the panel, with an option that only installs the engine. It already looks at the server before it changes anything, and it has tests on real systems.
- B. The commands of each system, inside of the panel. It would be a second list of the same thing, without the checks.
- C. The server downloads the script of the website. What it runs could be another version than the one that the panel knows.

**Which Podman**

- **The package of each system.** Its updates come with the ones of the system. The old systems have one that the panel cannot use.
- Another repository. It would have a newer one, and somebody else to trust with root.

## Decision

A, with the package of each system.

**The script that installs the panel**

- With no engine, and with a person in front, it asks: Docker, which is the answer of the key Enter, or Podman. It only asks where the system has a Podman that works. It asks after looking at the server, and before changing anything.
- With nobody in front, it installs Docker as before. `--engine podman` chooses it without a question.
- It installs one engine only when there is none. It never puts Podman next to Docker, or Docker next to Podman.
- The panel needs Podman 4.4. Debian 13, Ubuntu 24.04, Fedora 40 and the systems of the family of Red Hat 9, and what came after them, have it.
- `--only-engine docker|podman` installs the engine and nothing else, for a server that another panel manages. There Debian 12 can have Podman too, because the panel only asks 4.0 of another server. With this option, the user of `sudo` can use the engine: they enter the group `docker`, or get the socket of their own Podman, which goes on when they leave.
- It waits when the system is updating itself, as a new server does in its first minutes.

**The panel**

- Only an administrator with a session can ask for it, after reading what it does. The audit log says it.
- The command is one of four fixed texts: the two engines, in the two languages. It gives the script to the `sh` of root. The script is the one that the image of the panel has, and it goes through the same connection. Nothing that a person writes in the panel is part of them.
- It needs `root`, or a user with `sudo` without a password. The panel does not use the password of SSH for `sudo`, and does not ask for another one. Without it, it shows the command, to run it on the server.
- The panel shows what the script says while it works, and keeps the end of it until the next one. When the connection is lost, the installation goes on in the server until its user can use the engine, and the panel finds it when it is there.
- Where the panel does not know the system, it only shows the guides of the two engines, as before.
- It never installs one on its own server: without an engine there would be no panel.

**What does not change**

The script never touches a cluster, a firewall or SSH, and never repairs an engine that somebody has.

## Consequences

- An administrator of the panel already had the root of the servers that it enters with `root` or with the group `docker`. A user with `sudo` is a way to it too, and now the panel uses it, for this only.
- The script of Docker adds the repository of Docker to the system, and the panel does not check what it does. It is the same that a person does by hand.
- The user of SSH in the group `docker` has the power of root. The panel says it before.
- There is no button to remove an engine: its containers and its volumes would go with it.
- The list of systems is in the script and in the panel. A test compares them.

## Supersedes / Superseded by

Changes what [ADR 0011](0011-several-servers.md) says about installing Docker and about the commands of the panel, and completes [ADR 0026](0026-installer.md).
