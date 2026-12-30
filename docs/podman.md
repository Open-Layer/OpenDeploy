# Podman

The panel manages a server with Podman as it does one with Docker: its containers, images, volumes, networks, stacks, backups and history. It also shows the pods. The decision and its reasons are in [ADR 0017](adr/0017-podman.md).

It needs Podman 4 or later on the server. The tests of the project run with 5.4, and part of them ran with 5.7 too.

## Add a server with Podman

[The guide of the servers](servers.md#add-a-server) says how to add a server. The user of SSH decides which containers the panel manages:

| User of SSH | Containers |
|---|---|
| `root` | The ones of root |
| Another one | The ones of that user, without root. The panel does not see the ones of root or of other users |

On a server without Podman, [the panel can install it](servers.md#install-docker-or-podman), and it is ready.

One that you installed does not listen yet. Turn its socket on once, on the server:

- For root:

  ```bash
  systemctl enable --now podman.socket
  ```

- For another user, logged in as that user. The first line lets its containers go on after it leaves:

  ```bash
  sudo loginctl enable-linger "$USER"
  ```

  ```bash
  systemctl --user enable --now podman.socket
  ```

The panel finds it by itself, or with **Look again**. If the server has Docker and Podman, the form of the server has a choice. The panel uses one of them, and does not change it by itself later.

## Pods

A pod is a group of containers that share their network, and start and stop together. **Pods** is in the menu of a server with Podman.

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| See the pods, with their containers and ports | Yes | Yes | Yes |
| Start, stop and restart a pod | Yes | Yes | No |
| Delete a pod, with its containers | Yes | Yes | No |
| Delete a pod that has a container with access to the server | Yes | No | No |

- The panel does not create pods. Create them on the server, as with `podman pod create` or `podman kube play`, and they appear. To have several containers together from the panel, use a [stack](stacks.md).
- A container of a pod can change its name, its limits and when it starts again. For the rest, create the pod again.
- Deleting a pod keeps its volumes.

## What is different from Docker

- **Ports under 1024.** Without root, Linux does not let an application use them. Publish it on a higher port, or let the users of that server use the ports from 80. An administrator of the server decides it, because it is for every user:

  ```bash
  echo 'net.ipv4.ip_unprivileged_port_start=80' | sudo tee /etc/sysctl.d/90-unprivileged-ports.conf && sudo sysctl --system
  ```

- **Health checks of the containers.** Podman runs them with systemd. On a server without it, as Alpine Linux, a container with a check is always starting, and a stack that waits for it fails.
- **Limits of memory and processor.** Without root they need cgroups v2, which the current systems have. Choosing which processors a service uses, with `cpuset`, also needs that an administrator of the server [delegates it](https://github.com/containers/podman/blob/main/troubleshooting.md) to the user.
- **Limits of files and processes.** Without root, Podman ignores the `ulimits` of a service.
- **Images that you build on the server.** Podman calls them `localhost/NAME`. Write that whole name in the panel: `NAME` alone is the one of Docker Hub, as in Docker. Only an administrator can give an image a name that starts with `localhost/`.
- **Dockerfiles.** A step with `RUN --network=host`, and an image that is a file of the server, as `FROM docker-archive:/root/app.tar`, need an administrator. So an automatic deployment cannot have them. The name of a Dockerfile cannot end in `.in`.
- **Volumes.** A service cannot mount only a folder of a volume, with `subpath`, and the path of a mount cannot have a comma or a quote.
- **Stopping a build.** Podman ends the step where it is before it stops.
- **Rights of a container.** Podman gives fewer than Docker, and `ping` is one that is missing. A stack can ask for it with `cap_add: [NET_RAW]`, and an administrator has to accept it.
- **Registries without TLS**, as one at `localhost:5000`. Podman needs a line that allows it, in a file of `/etc/containers/registries.conf.d/`:

  ```toml
  [[registry]]
  location = "localhost:5000"
  insecure = true
  ```

- **Networks.** The main one is `podman`, and not `bridge`. Before Podman 6, a new network that somebody creates on the server takes some seconds to appear.
- **A random port** of the server becomes a fixed one when the panel changes its container.

## What it does not do

- Turn on the socket of a Podman that is already there.
- Manage two engines, or two users, of the same address as two servers.
- Create pods, or read files of Kubernetes.
