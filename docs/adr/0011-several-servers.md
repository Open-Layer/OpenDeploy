# 0011 — Several servers

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer approved this decision directly on 2026-12-28, without a decision issue. The maintainer chose SSH in the place of an agent, and a form in the panel that adds a server, tests the connection and detects Docker.

## Context

v0.4.0 manages several servers from one panel, with a dashboard for all of them and permissions for each server ([ADR 0001](0001-product-scope-and-roadmap.md)). [The roadmap](../ROADMAP.md) left one thing to decide first: how the panel reaches the other servers. It expected an agent on each one.

What the project already has decides a good part:

- The API of Docker is the power of root on its server ([ADR 0006](0006-security-model.md)). A panel for ten servers has that power on the ten.
- The rest of the code reaches Docker through one interface, of 42 methods ([ADR 0004](0004-architecture-and-repository-layout.md)). The rules about the access to the host are behind it, in one package.
- 49 of the 75 operations of the API are about one server.
- The backend never runs a shell or an external program.
- As few third-party dependencies as possible ([ADR 0003](0003-technology-stack-and-dependencies.md)).
- The installation guide can keep the panel closed to the network, and people reach it through an SSH tunnel.

## Options

The public documentation of Docker, OpenSSH and Portainer was read on 2026-12-28, to know which ways exist. The code of other panels was not.

**How the panel reaches another server**

- **A. The port of Docker, with TLS.** Docker can listen on port 2376 and ask for a certificate. There is no agent.
- **B. SSH.** The panel enters each server with a key and uses the socket of Docker from there. There is no agent.
- **C. An agent that waits.** A small container on each server listens on a port, and the panel calls it.
- **D. An agent that calls.** The same container listens on nothing. It calls the panel, and the panel uses that connection to ask for things.

| | A. Docker with TLS | B. SSH | C. The agent waits | D. The agent calls |
|---|---|---|---|---|
| What each server needs | Changing the configuration of Docker, and creating certificates | One line in a file of a user | A container | A container |
| What has to be updated on each server | Nothing | Nothing | The agent | The agent |
| Ports to open on each server | 2376 | The one of SSH, which is usually open | One | None |
| Ports to open for the panel | None | None | None | One |
| A server behind a router or a closed firewall | No | No | No | Yes |
| Who steals the data of the panel | Is root on every server | Is root on every server | Is root on every server | Also has to take the place of the panel in the network |
| Processor, memory and disk | No: Docker does not say them | With a command that only reads | Yes | Yes |
| New dependency | None | None: `golang.org/x/crypto` has it, and the panel already uses that module | None | None |

- The documentation of Docker says that whoever has the keys of option A has root on the server. It is the same in every option, because the API of Docker is that power.
- The documentation of Docker offers SSH as one of its two ways to protect a remote Docker.
- An agent needs an image on each server, and the project has not published one yet ([ADR 0007](0007-distribution-as-a-container.md)).

**How SSH reaches Docker**

- **1. The socket, through the connection.** SSH joins a connection of the panel to the socket of Docker of the other server. Nothing runs there. One connection of SSH carries many things at once.
- **2. `docker system dial-stdio`.** It is what the client of Docker does. It starts a program on the server for each connection, needs that client there, and OpenSSH limits them to 10 in one connection. It works where SSH has the forwarding disabled.

**Permissions for each server**

- **X. One role, and a list of servers.** Simple. Somebody who is an operator in the tests cannot be a viewer in production.
- **Y. A role for each server.** An operator in one, a viewer in another, and nothing in the rest.
- **Z. Teams, or roles that people define.** The most complete, with more screens and more combinations to test. It can be added later on top of Y.

## Decision

**B, 1 and Y:** SSH without an agent, the socket of Docker through that connection, and a role for each server.

There is nothing to install or to update on the other servers, and the panel opens no port. A server is added from a form of the panel. The price is that the panel has to reach the SSH of each server, and that the data of the panel is enough to enter all of them.

**What was checked**

Experiments outside of the repository, with only the standard library and `golang.org/x/crypto/ssh`, reached a real Docker about 75 ms away through a server of OpenSSH 9.9:

- 24 integration tests of the package that talks to Docker passed through it. They cover the terminal, the logs, the statistics, the events, the downloads and the deployments, and took about as long as without SSH. The test of the cleanup did not run, because it deletes what other people have on the machine.
- The detection of Docker told apart the four cases of the table below. The two without the socket were simulated with another path.
- 60 things were open at once in one connection.
- When the connection is cut, what was open ends at once. When it stops answering without being cut, the panel notices it with a question that has a limit of time: with one of 5 seconds, a live view ended after 6.6.
- The server of SSH of the experiments was on the same computer as the panel, and the distance was between it and Docker. A deployment that loses the connection in the middle is not proven yet. It is the first thing to test when this is built.

**Adding a server**

Everything happens in one form of the panel:

| Field | |
|---|---|
| Name | How the panel shows the server |
| Address | A name or an IP address |
| User of SSH | `root` at the start |
| Port | `22` at the start |
| Tags | Optional, to group and to filter the servers |
| Key of the panel | Its public half, with a button to copy it. The person adds it to `~/.ssh/authorized_keys` on the server |

- **Test connection** says whether the panel enters, which system the server has, and whether it has Docker. **Add** does the same test, and only adds a server that the panel can enter.
- The panel has one key for all the servers. It creates it the first time that somebody opens the form. So the same line works on every server, also when somebody prepares them before.
- The panel never asks for a private key. Since v1.2.0 it can enter with a password instead of its key: see [ADR 0031](0031-password-of-ssh.md).
- The server of the panel needs none of this. It stays on the list as the first server, with its socket.

**Detecting Docker**

| What the panel finds | What it says |
|---|---|
| Docker answers | Its version. The server is ready |
| Docker is there, and the user cannot use it | The command that adds the user to the group `docker` |
| Docker is installed and stopped | That it has to be started |
| There is no Docker | That it has to be installed, with a link to the guide of Docker |

- A server without Docker can be added too. The panel shows its processor, memory and disk, and looks again each time that it connects and when somebody asks for it. When Docker is there, its pages appear.
- The panel does not install Docker. That would need changes in the system of the server. Since the version after v1.2.0 it can do it, when an administrator asks for it: see [ADR 0038](0038-install-the-engine.md).

**The rule about external programs**

The backend never runs a shell or an external program ([ADR 0006](0006-security-model.md)). On the server of the panel that does not change: the client of SSH is a library, and there is no `ssh` in the image. On the other servers there is one exception, with two texts that are inside the binary:

- One detects the system and Docker.
- One reads the processor, the memory, the load and the uptime from `/proc`, and the space of the disk of Docker.

They only read, and nothing that a person writes in the panel becomes part of them. Everything else goes to the API of Docker through the official SDK. A test checks that no other command exists. Since v1.2.0 an administrator can also open a shell, in which the panel writes nothing: see [ADR 0032](0032-terminal-of-the-server.md). After it came the fixed commands that install an engine on a server without one: see [ADR 0038](0038-install-the-engine.md).

**The key**

- The private half is encrypted in the database, as the credentials of the registries. The API never returns it, and the log never has it.
- Whoever has the key enters the servers with the user that each one has. It is `root` or one of the group `docker`, which has the same power.
- Deleting a server from the panel does not remove the line from that server, and the page says it. An administrator can create another key, and then each server needs the new line.
- One key for each server would be simpler to remove, and would make each server different to add. All the keys would be in the same place, so whoever steals the data of the panel would have them all in both cases.
- The first time, the panel keeps the fingerprint of the server and shows it in the result of the test. If it changes later, the panel does not connect, says it, and an administrator decides.

**The connection**

- One for each server, which stays open and carries everything: the pages, the logs, the terminals and the deployments.
- The panel asks every 15 seconds whether the other side is there, and closes the connection if it does not answer. The library has no time limits for each thing inside of it, so this is what ends the ones that wait.
- After losing it, the panel tries again by itself, each time after a longer wait, up to one minute.
- If the server refuses the key, the panel does not try again by itself. Servers of SSH block the addresses that fail many times.
- The SSH of the server has to allow the forwarding, as it does by default. If it does not, the panel says which option of its configuration it is, and does not change it.

**When a server does not answer**

- The panel says that it is not connected, why and since when, and the other servers work as always. Its containers do not notice.
- A deployment needs the connection until it ends. If it is lost in the middle, the panel waits for one minute to finish or to bring the previous containers back. After that the stack says that it was interrupted, as it does today when the panel stops, and deploying it again finishes the work.

**What belongs to a server, and what to the panel**

| Of each server | Of the whole panel |
|---|---|
| Containers, images, volumes and networks | Users |
| Stacks, whose name can exist again on another server | Templates of the catalog |
| Events, statistics, cleanup and information | Registries |

- What exists before the upgrade stays on the first server.
- Docker receives the password of a registry to download an image. So a registry says where it is used: on every server, or on one. The address `localhost` is another registry on each server, and one with that address is always of one server. Otherwise an operator of another server could listen there and receive its password.

**Permissions**

| | Administrator | Operator of a server | Viewer of a server | Without a role there |
|---|---|---|---|---|
| The server and its resources | All | As an operator today | As a viewer today | It does not exist |
| Add, edit and delete servers | Yes | No | No | No |
| Users, registries and templates | Yes | No | No | No |

- An administrator is one of the whole panel. Whoever has access to the host on the server of the panel can read its data, and with them has every server.
- The users of today keep their role on the first server. On a new server only the administrators have one, until they give it to somebody.
- The panel answers that a server does not exist to whoever has no role there. A test calls every operation of a server with a user of another one.
- Whoever is an operator of some server sees the files of the templates, as an operator does today.
- Adding servers is a new permission, `servers.manage`.

**API and interface**

- The operations of a server have it in their path: `/servers/{server}/containers`. The paths of before disappear. No version is published, so nobody depends on them.
- With one server, the interface is the one of today. With more, the side menu has a list to choose the server, and the address of each page says which one it is.
- The dashboard of all the servers shows, for each one, whether it is connected, its processor, memory and disk, and how many containers run or have a problem. It only shows the servers of each user.

**What v0.4.0 does not have**

- An agent, and so servers that the panel cannot reach through SSH.
- Passwords of SSH, private keys that people paste, or going through another server to reach one.
- Installing Docker on a server.
- Moving a stack from one server to another, or installing one on several servers at once.
- Networks between servers, Docker Swarm or Kubernetes.
- An administrator of only one server.

**Tests**

- The unit tests have a server of SSH in the same process, which the same library brings: another fingerprint, a key that is refused, the forwarding disabled, each result of the detection, and a connection that is lost or that stops answering at each step of a deployment.
- The integration tests run twice on the disposable machine: against its Docker, and through SSH.
- The end-to-end tests use two servers. The second one is a container with its own Docker and SSH, which is only for the tests.
- Before the version, the guide is followed on a second clean server.

**What was found while building it**

Added on 2026-12-28, after the approval. It changes no decision.

- OpenSSH needs two options to join the panel to the socket of Docker: `AllowStreamLocalForwarding`, and `AllowTcpForwarding` too. Most systems allow both. Alpine Linux closes the second one, and the panel says it.
- A deployment that lost its connection in the middle went on when it came back, against a real Docker.
- The integration tests give the same results against Docker and through a real OpenSSH. They took about 9 % more time through it, on a machine where a request to Docker takes about 65 ms.
- Somebody can have a page open when its server goes away. The page keeps what it had, and what the person was writing in it. It says that the server is not there, and loads again when it is back.

An independent review of the security found these, which are fixed:

- A server under the control of somebody else could fill the memory of the panel with an answer without an end, or stop it with one that was empty. What a server says has a limit now, also under SSH.
- What was changing on a server could go on in another one, when an administrator changed the address in the middle. The panel enters a server that changes with a new connection, and does not do it while something changes there. An administrator can insist: what does not end in a few seconds is left in the middle.
- The registries at `localhost` have more names than that one, as `127.1` or `ip6-localhost`. All of them are of one server.

## Risks

| Risk | What reduces it |
|---|---|
| **Whoever takes the panel, or its data, has every server.** The data has the key and what opens it, so a stolen backup is enough. | The protections of today, and a firewall that only lets the panel reach SSH. The guide says that a backup of the panel is as sensitive as the root of all the servers. |
| Somebody takes the place of a server the first time. | The result of the test shows the fingerprint, for who wants to compare it. Whoever does it does not get the key, but would receive what is deployed there. |
| SSH open to everybody receives attacks. | The panel does not need it open to everybody: only to its own address. |
| The Docker of a server lies to the panel. | What a server says is never trusted: it has limits of size and time. It can only lie about itself. |
| The wrong server: somebody deletes in production what was for the tests. | The name of the server is always on the screen, and in what the panel asks before deleting something. |
| A server with an intruder receives the passwords of the registries that it uses. | The registries that are only for some servers. An account of the registry that can only read is the best protection. |
| A far server is slow: each question to Docker takes the time of the trip. | One connection that stays open, and asking for several things at once. |

## Consequences

- No new dependency, no new port, and nothing to install on the other servers.
- The panel has to reach the SSH of each server. One behind a router needs a private network, or opening that port.
- [The roadmap](../ROADMAP.md) changes: v0.4.0 has a connection over SSH in the place of "Remote agent of OpenDeploy". An agent that calls the panel can be added later for the servers that SSH does not reach. The rest of the code would not notice, because both only give a connection to the socket of Docker.
- The backup of the panel has the key. After restoring it, the servers connect by themselves. If only `secret.key` is lost, the panel creates another key, and each server needs the new line.
- Every operation of a server changes its path, and the database gets the server of each stack and the role of each user on each server. Going back to v0.3.0 needs the copy of the database from before.
- [ADR 0006](0006-security-model.md) changes with this decision: the roles for each server, the key of SSH, the two commands that only read and the new permission.
- Podman uses the same way, because it also has a socket. The command that detects Docker looks for it too: see [ADR 0017](0017-podman.md).
