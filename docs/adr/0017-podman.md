# 0017 — Podman

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer approved Podman as the scope of v0.9.0, with its containers of root and of other users, and its pods, in [ADR 0001](0001-product-scope-and-roadmap.md). On 2026-12-28 the maintainer asked to go on until v1.0.0 without a review between versions. **How it works was decided under that instruction, and all of this document waits for the review of the maintainer.**

## Context

Podman runs containers without a service that is always there, and without root if somebody wants. It has an API that answers as the one of Docker, in a socket of its own. The panel should manage a server with Podman as it does one with Docker.

What the project already has decides a good part:

- One package talks to the engine, through one interface ([ADR 0004](0004-architecture-and-repository-layout.md)). The rules about the access to the server are behind it ([ADR 0006](0006-security-model.md)).
- The panel reaches the socket of another server through SSH, and detects what is there with a fixed command that only reads ([ADR 0011](0011-several-servers.md)).
- As few third-party dependencies as possible ([ADR 0003](0003-technology-stack-and-dependencies.md)).

## Options

**How the panel talks to Podman**

- **A. The API of Docker that Podman has, with the SDK that the panel already uses.** Almost everything of the panel works, and what is different is in one place.
- B. The own API of Podman, with its own library. It has everything of Podman. It would be a second implementation of 60 operations, and its library brings some hundreds of modules.

**How the panel knows the pods**, which the API of Docker does not have

- **1. A few requests to the own API of Podman**, with the HTTP of the standard library. It is in the same socket.
- 2. The library of Podman, only for them. It has the same cost as B.
- 3. Without pods. The roadmap has them.

**Which engine of a server the panel uses**

- **X. One for each server.** The panel detects it, and a person can choose when there are two.
- Y. The two at the same time, in one server of the panel. Every page would need to say which one it is about.

## Decision

A, 1 and X.

**The engine of a server**

- The panel looks for Docker, for the Podman of the user of SSH, and for the Podman of root. It uses the first one that the user can use, and the form offers the other one when there are two.
- It keeps the one that it found. Another engine that somebody installs later does not change where the stacks of a server are. A person can change it in the form of the server.
- The sockets are `/var/run/docker.sock`, `/run/podman/podman.sock` and `/run/user/UID/podman/podman.sock`. Nobody writes one: the panel does not connect to another path.
- **The user of SSH decides which containers they are.** With `root`, they are the ones of root. With another user, they are the ones of that user, without root. The page of the server says it. The panel does not become root, and does not see the containers of others.
- The texts of the interface say Docker or Podman, as the server that they are about.

**What is different, and the panel adapts**

What Podman says in another way is written as Docker does in the place where the panel receives it, so the rest of the code does not know which one it is: the names of the images and of the main network, the limits of processor, the statistics, the states, the health, the events, the errors, the options of the volumes and of the networks, and what a cleanup deleted. When Podman does not do something that the panel asks for, and it changes nothing important, the panel leaves it out.

**The rules about the access to the server** are the same, and the same tests check them on the two engines. A container of a Podman without root cannot do on the server more than its user. The panel asks for the same permission anyway: that user has its files, its keys and all its containers.

Podman gives a container, and a build, things of the server that Docker does not. An independent review of the security, and reading how Podman does it, found these. Only who has the permission `host.access` can use them:

| What Podman does | What the panel does |
|---|---|
| It does not say the capabilities that every container has. By them the panel knew that its proxy, and the containers of its copies, have access to the server | It knows the proxy by its label, and a copy by its label and its name. Nobody else can write them, and the ones that an image brings do not count |
| `pid: ns:/proc/1/ns/pid` joins the processes of the server, and the same with its memory, its name, its users and its network | Knows which words are of a container that is apart. Every other one counts as access |
| It reads the mounts and the labels of a container again, as the text of a command: a comma in a path chooses the volume of somebody else | Refuses a comma or a quote in a path, and a `=` in the name of a label, for everybody |
| A short name of an image, as `nginx`, is first the one that somebody built in the server | Always sends the whole name, and an image that starts with `localhost/` only gets its name from who has the permission |
| It obeys some labels: they choose a unit of systemd, and when it starts again | Those labels need the permission |
| A step of a Dockerfile can use the network of the server, and an image can be a file of the server | Reads the Dockerfile before the build. Every line counts as the start of an instruction, because who writes it can hide one from a reader that is not the one of Podman |
| It gives a Dockerfile whose name ends in `.in` to another program of the server, which can put any file in it | Refuses it for everybody |

**The copies** ([ADR 0014](0014-backups.md)) use two things of Podman in another way:

- When somebody downloads a folder of a container, Podman changes the owner of every file, and leaves out the folders that are called `dev`, `proc` or `sys`. So the panel reads the volume with the `tar` of the image of the copies, in the same container, which has nothing else.
- Podman creates the folders of the server that a container asks for and are not there. A copy to a disk that is not mounted would fill the main one. So the panel asks first its own API, which refuses a folder that does not exist, for a container that never starts.

**Pods**

| | |
|---|---|
| What the panel does | Shows them, with their state, their ports and their containers. Starts, stops, restarts and deletes them |
| Permissions | The ones of the containers: `resources.read`, `containers.run` and `resources.write` |
| One with access to the server | If one of its containers has it, only who has `host.access` deletes the pod |
| The one of the panel | Nobody changes it from the panel |
| Changing a container of a pod | Its name, its limits and when it starts again. For the rest it would need a new container, which would be out of the pod, so the panel refuses it |
| Creating them | The panel does not. The API of Docker cannot put a container in a pod. A stack is the way of the panel to have several containers together |

**The panel itself on Podman**

`deploy/opendeploy.container` is a unit of systemd that Podman reads, with or without root. The panel has there the same limits as on Docker, with one difference: the socket of Podman is only for its own user, so the panel has the number 0 in its container. Without root, that is the user of the server that owns the containers. With root, it is root without any capability, as the group of the socket is for Docker: whoever controls the socket controls the server.

It turns off the labels of SELinux for that container, because they do not let it use the socket.

**The exception to the rule about the SDK**

[ADR 0006](0006-security-model.md) says that the panel only reaches the engine through the official SDK. Seven requests to the own API of Podman do not. Four are the ones of the pods: list, start, stop and delete. Two only read: the list of the containers says their pod and their health, and the description of a container says whether somebody stopped it. The last one creates a container that never starts, to know whether a folder of the server exists, and the panel deletes it:

- They go through the same connection as the others, and never to another address.
- Their paths are fixed, and the identifier of a pod or of a container is the only thing that changes in them. The panel takes it from what Podman answered, and not from what a person wrote.
- The container of the last one only has an image, and the folders that the container of the person will have, to read. The rules about the access to the server come first.
- An answer has a limit of size.

## Consequences

- No new dependency.
- Version 4.0 of Podman is the oldest one that can work. The tests run with 5.4, and part of them ran with 5.7 too.
- Each change of the package that talks to the engine has to be tested on the two. `make integration-podman` does it.
- A server with Podman needs its socket, which is off after the installation. [The guide](../podman.md) says how to turn it on.

**What works in another way on Podman**

- **Without root**, no application can use a port under 1024, unless an administrator of the server changes a setting of its Linux. So the proxy of the domains needs other ports, or root.
- **The health checks of the containers** need systemd in the server. Without it, a container is always starting, and a deployment that waits for it fails when its time ends.
- **An image that somebody built on the server** is `localhost/NAME`, and the panel needs that whole name. `NAME` is the one of Docker Hub, as in Docker.
- A service cannot mount only a folder of a volume. Podman would mount all of it and say nothing, so the panel refuses it.
- Without root, Podman ignores the limits of a service in `ulimits`, and does not say it.
- The panel does not know that a container has devices of the server, without root, or its control groups, when somebody created it with nothing else that gives access. Podman does not say it in its description.
- A container has fewer rights than in Docker. An image that needs `ping`, or another right, has to ask for it, and an administrator has to accept it.
- Podman does nothing when somebody stops a pod where one container already ended, and its restart fails when the pod publishes a port without root. The panel stops what is left, and restarts a pod in two steps.
- A random port of the server becomes a fixed one when the panel changes the container.
- A build that somebody stops ends the step where it is, on the server. The panel does not use what it leaves.
- Podman says nothing about new networks before its version 6, so the page of the networks shows them some seconds later.
- A registry without TLS, also the one of `localhost`, needs a line in the configuration of Podman.
- A container that uses the network of another one has its own name in the network.
- Podman does not say which part of a range the containers of a network use.
- Podman gives no identifier to an installation. The panel uses the name of the machine and the folder of its data, so it does not notice that a server was installed again with the same name. The fingerprint of SSH says it.
- Who can see the log of a build from Git sees the name that the panel gave to its cache.

## References

- [Podman: `podman system service`](https://docs.podman.io/en/latest/markdown/podman-system-service.1.html)
- [Podman: API](https://docs.podman.io/en/latest/_static/api.html)
