# Several servers

The panel manages the Docker of its own server, and the Docker or the [Podman](podman.md) of other servers that it enters with SSH. The panel installs nothing on them, unless an administrator asks for Docker or Podman, and it opens no port. The decision and its reasons are in [ADR 0011](adr/0011-several-servers.md).

With one server, the panel does not ask for one. With more, the side menu has a list to choose the server, and **Servers** shows how all of them are.

## What each role can do

| Action | Administrator | Operator of a server | Viewer of a server | Without a role on it |
|---|---|---|---|---|
| See the server and what it has | Yes | Yes | Yes | It does not exist for them |
| Change what it has | Yes | Yes | No | No |
| Add, edit, restart and delete servers, and install Docker or Podman | Yes | No | No | No |
| Open a terminal of the server | Yes | No | No | No |
| Users, registries and templates | Yes | No | No | No |

An administrator is one of the whole panel. Anybody else has a role on each server, or none. On a new server only the administrators have access, until they give a role to somebody in **Users**.

## Add a server

The server needs SSH, and an address that the panel can reach. It can have Docker, Podman or none of them.

1. In **Servers**, choose **Add a server**, and how the panel enters:

   - **With the key of the panel.** It is the best one. The form shows the key, which is the same for every server.
   - **With a password.** The one of the user on that server. The panel keeps it encrypted, and nobody sees it again. Go on with step 3.

2. For the key: on the server, add that line to `~/.ssh/authorized_keys` of the user that the panel will use. This user is `root`, or one of the group `docker`. With [Podman](podman.md#add-a-server-with-podman), it is the one that has the containers:

   ```bash
   mkdir -p -m 700 ~/.ssh && echo 'THE LINE OF THE PANEL' >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
   ```

3. In the form, write a name, the address, the user and the port. The tags are optional: they group the servers, and the search finds them.

4. **Test the connection** says whether the panel enters, which system the server has, and whether it has Docker or Podman. It also shows the fingerprint of the server. To be sure that it is yours, compare it with the one that the server says:

   ```bash
   ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
   ```

5. **Add the server**. The panel does the same test, and only adds a server that it can enter. When the server has no Docker or Podman, you can choose [one to install](#install-docker-or-podman).

## Install Docker or Podman

On a server that has none, the panel can install one of them. Choose it when you add the server, or later in its **Dashboard**. The decision and its reasons are in [ADR 0038](adr/0038-install-the-engine.md).

- **Docker** comes from [the script of Docker](https://docs.docker.com/engine/install/). If the panel does not enter as `root`, its user enters the group `docker`, which has the same power.
- **Podman** comes from the packages of the system. If the panel does not enter as `root`, the containers are of its user, without root. The [guide of Podman](podman.md) says what changes.
- The panel offers what works on each system:

  | System | Docker | Podman |
  |---|---|---|
  | Debian | 11 or later | 12 or later |
  | Ubuntu | 22.04 or later | 24.04 or later |
  | Fedora | 40 or later | 40 or later |
  | RHEL, Rocky Linux, AlmaLinux and Oracle Linux | 8 or later | 9 or later |
  | CentOS Stream | 9 or later | 9 or later |

- It needs to enter as `root`, or with a user whose `sudo` does not ask for a password. With another one, the panel shows a command to run on the server.
- It takes some minutes, and goes on if you leave the page. A server that is updating itself makes it wait.
- It stops on a server with Kubernetes, and never changes the firewall or SSH. The panel has no button to remove what it installed.

## What the panel says about a server

| What it says | What to do |
|---|---|
| **Without Docker or Podman** | [Install one of them](#install-docker-or-podman) from the panel, or do it on the server as the guide of [Docker](https://docs.docker.com/engine/install/) or of [Podman](https://podman.io/docs/installation) says. The panel shows the processor, the memory and the disk meanwhile. It finds it by itself, and then its pages appear. |
| **This user cannot use Docker** | Add the user to the group `docker`, and choose **Look again**. |
| **Docker is installed, and it does not run**, or **Podman** | Start it on the server. For Podman, the panel shows the command that [turns its socket on](podman.md#add-a-server-with-podman). |
| **SSH does not let the panel reach Docker** | The configuration of SSH closes the way. It needs `AllowStreamLocalForwarding` and `AllowTcpForwarding`, both with `yes` or `local`. They are open in most systems, and Alpine Linux closes the second one. |
| **The panel cannot reach this server** | It is off, or something in the network does not let the panel in. The panel tries again by itself. |
| **The connection with this server was lost** | What runs on it goes on. The panel tries again by itself. |
| **The server does not accept the key of the panel** | The line is not in `authorized_keys` of that user, or its files can be written by others. The panel does not try again until somebody asks, because servers of SSH block who fails many times. |
| **The server does not accept the user or the password** | One of them is wrong, or SSH does not accept passwords for that user. For `root`, many systems only accept a key: the option is `PermitRootLogin`, in the configuration of SSH. Edit the server to write the password again. |
| **This server has another fingerprint** | Somebody installed it again, or another machine answers in its place. The panel does not connect until an administrator compares the fingerprints and accepts the new one. |

## The connection

- There is one for each server, which stays open. The panel asks every 15 seconds whether the server is there, and connects again when it is lost.
- A deployment waits up to one minute for a connection that is lost in the middle, and goes on when it is back. After that, the stack says that it was interrupted. Deploy it again to finish it.
- On the other servers, the panel runs two fixed commands by itself. They only read what the system is, whether it has Docker or Podman, and how much processor, memory and disk it uses. Another one [installs Docker or Podman](#install-docker-or-podman) when an administrator asks for it. Everything else goes to the API of that engine, and to the terminal when somebody opens it.
- With a password, the panel says it only after it checks the fingerprint of the server. Another address, port or user needs the password again.

## Terminal of a server

**Open the terminal**, in the **Dashboard** of the server or in its menu in **Servers**, opens a shell on the server itself. The decision and its reasons are in [ADR 0032](adr/0032-terminal-of-the-server.md).

- Only administrators can open it. The audit log says who did it, and not what they typed.
- On another server, it is the shell of the user of SSH. It works without Docker too.
- On the server of the panel, it is the one of `root`. The first time, the server downloads a small image to do it, and needs the Internet. With Podman or Docker without root, the panel cannot do it.
- A command that has to go on after you close the terminal needs `nohup`, `tmux` or `systemd-run`, as with SSH.

## Restart a server

**Restart the server**, in the **Dashboard** of the server or in its menu in **Servers**, restarts the whole machine, and not only its containers. The decision and its reasons are in [ADR 0030](adr/0030-restart-the-server.md).

- Everything on it stops in order, for a few minutes. On the server of the panel, the panel stops too, and comes back with it.
- Afterwards, only the containers with **Start again** in **Always** start. With Podman, the server also needs its service `podman-restart`.
- When the server updates its system, the panel says that it asks to wait. When the panel changes something there, as a deployment, you can wait or go on.
- The first time, the server downloads a small image to do it, and needs the Internet.
- It needs systemd, which almost every Linux has. With Podman or Docker without root, the panel cannot do it.

## The key

- Whoever has the private half of the key enters every server. It is encrypted in the data of the panel, next to what opens it. So the panel and its [backups](../deploy/README.md#back-up) are as sensitive as the root user of all the servers.
- A firewall on each server that only lets the address of the panel reach SSH is the best protection.
- **SSH key**, in **Servers**, creates another one. The panel stops entering every server until each one has the new line. Delete the old one from them.
- Deleting a server from the panel does not take the line away from it. Delete it from `authorized_keys`.

## What belongs to each server

- The containers, the images, the volumes, the networks and the stacks are of one server. Two servers can have a stack with the same name.
- The users, the templates of the catalog and the registries are of the whole panel. A registry says where it is used: on every server, or only on one. Docker receives the password of a registry when it downloads an image, so a server with an intruder can read the ones that it uses. An account that can only read is the best one.
- While something changes on a server, as a stack or a container, the panel does not change its address, renew the key or delete it. An administrator can go on anyway: what does not end in a few seconds is left in the middle.
- `localhost` is another registry on each server. One with that address is always of one server.
- Deleting a server does not touch what runs on it. The panel forgets the files of its stacks, the roles of the people there and the registries that are only for it.

## What it does not do

- Reach a server that is behind a router or another server.
- Use private keys that somebody has, or enter a server that asks for a second factor in SSH.
- Remove or update the Docker or the Podman of a server.
- Move a stack from one server to another, or connect the networks of two servers.
