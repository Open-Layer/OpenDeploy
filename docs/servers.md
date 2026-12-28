# Several servers

The panel manages the Docker of its own server, and the Docker or the [Podman](podman.md) of other servers that it enters with SSH. Nothing is installed on them, and the panel opens no port. The decision and its reasons are in [ADR 0011](adr/0011-several-servers.md).

With one server, the panel does not ask for one. With more, the side menu has a list to choose the server, and **Servers** shows how all of them are.

## What each role can do

| Action | Administrator | Operator of a server | Viewer of a server | Without a role on it |
|---|---|---|---|---|
| See the server and what it has | Yes | Yes | Yes | It does not exist for them |
| Change what it has | Yes | Yes | No | No |
| Add, edit and delete servers | Yes | No | No | No |
| Users, registries and templates | Yes | No | No | No |

An administrator is one of the whole panel. Anybody else has a role on each server, or none. On a new server only the administrators have access, until they give a role to somebody in **Users**.

## Add a server

The server needs SSH, and an address that the panel can reach. It can have Docker, Podman or none of them.

1. In **Servers**, choose **Add a server**. The form shows the key of the panel, which is the same for every server.

2. On the server, add that line to `~/.ssh/authorized_keys` of the user that the panel will use. This user is `root`, or one of the group `docker`. With [Podman](podman.md#add-a-server-with-podman), it is the one that has the containers:

   ```bash
   mkdir -p -m 700 ~/.ssh && echo 'THE LINE OF THE PANEL' >> ~/.ssh/authorized_keys && chmod 600 ~/.ssh/authorized_keys
   ```

3. In the form, write a name, the address, the user and the port. The tags are optional: they group the servers, and the search finds them.

4. **Test the connection** says whether the panel enters, which system the server has, and whether it has Docker or Podman. It also shows the fingerprint of the server. To be sure that it is yours, compare it with the one that the server says:

   ```bash
   ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
   ```

5. **Add the server**. The panel does the same test, and only adds a server that it can enter.

## What the panel says about a server

| What it says | What to do |
|---|---|
| **Without Docker or Podman** | Install one of them on the server, as the guide of [Docker](https://docs.docker.com/engine/install/) or of [Podman](https://podman.io/docs/installation) says. The panel shows the processor, the memory and the disk meanwhile. It finds it by itself, and then its pages appear. |
| **This user cannot use Docker** | Add the user to the group `docker`, and choose **Look again**. |
| **Docker is installed, and it does not run**, or **Podman** | Start it on the server. For Podman, the panel shows the command that [turns its socket on](podman.md#add-a-server-with-podman). |
| **SSH does not let the panel reach Docker** | The configuration of SSH closes the way. It needs `AllowStreamLocalForwarding` and `AllowTcpForwarding`, both with `yes` or `local`. They are open in most systems, and Alpine Linux closes the second one. |
| **The panel cannot reach this server** | It is off, or something in the network does not let the panel in. The panel tries again by itself. |
| **The connection with this server was lost** | What runs on it goes on. The panel tries again by itself. |
| **The server does not accept the key of the panel** | The line is not in `authorized_keys` of that user, or its files can be written by others. The panel does not try again until somebody asks, because servers of SSH block who fails many times. |
| **This server has another fingerprint** | Somebody installed it again, or another machine answers in its place. The panel does not connect until an administrator compares the fingerprints and accepts the new one. |

## The connection

- There is one for each server, which stays open. The panel asks every 15 seconds whether the server is there, and connects again when it is lost.
- A deployment waits up to one minute for a connection that is lost in the middle, and goes on when it is back. After that, the stack says that it was interrupted. Deploy it again to finish it.
- On the other servers, the panel only runs two fixed commands. They read what the system is, whether it has Docker or Podman, and how much processor, memory and disk it uses. Everything else goes to the API of that engine.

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
- Use passwords of SSH, or private keys that somebody has.
- Install Docker or Podman.
- Move a stack from one server to another, or connect the networks of two servers.
