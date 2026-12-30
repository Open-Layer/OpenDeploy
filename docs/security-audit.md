# Security audit of v1.0.0

On 2026-12-28, before v1.0.0, the whole panel was reviewed at once, starting from what [the security model](adr/0006-security-model.md) promises. The versions before had a review each. What entered after it had [two more](#the-additions-of-v100).

**It is a review of the project itself.** Nobody outside of it did one. Whoever needs that should ask for it before trusting the panel with something important.

## What was reviewed

| Part | What it was about |
|---|---|
| Who enters, and what each one can do | Logins, sessions, the second factor, tokens, roles for each server, the audit log, streams and terminals |
| What reaches the server | Containers, stacks, images, volumes, builds, the proxy and the copies, with Docker and with Podman |
| What comes from others | Repositories, Dockerfiles, archives, webhooks, addresses that a person writes, and answers of other services |
| Third-party software | The known vulnerabilities of the Go modules, of Go itself and of the npm packages, with `make audit` |

The review read the code, and wrote a test for each problem that it suspected. What is below was proved that way, except where it says something else.

## What was found, and corrected

| Severity | Problem | What changed |
|---|---|---|
| High | An operator could give the name of an image to another one between the moment when the panel read its labels and the one when the engine used it. The new container got the labels of the stack of others, and the panel took it for one of them. | The name is reserved while the container is created. The panel looks at the new container before it starts, and deletes it if it has a label that nobody asked for. |
| Medium | An operator could leave an image in the server with the name that an administrator would use later, in a container with access to the server. | Such a container only starts from an image that an administrator downloaded, or from its identifier. The panel downloads it again by itself. |
| Medium | On Podman, the labels of an image could say that a service of a stack was a unit of systemd, or that it updates itself. | The labels of the images of a stack have the same rule as the ones of a container. |
| Medium | An operator could share the network of a container with access to the server, and reach what it only shows to itself. | It needs the permission `host.access`. |
| Medium | Whoever has no user could fill the audit log with names and texts of their own. | A field that an operation does not have is not in the log, and a name that the panel does not know is cut. |
| Medium | A terminal or a stream that was open stayed open when its user lost the permission on that server, until the session ended. | The panel checks the permissions that each one used, and not only the session. |
| Medium | Who has the current session of somebody could try passwords for its account from many addresses, in the operations that ask for the current one. | There is a limit for each user, from any address. |
| Low | The address of a webhook has a secret, and it was in the log of the panel when a request failed. | The log has the address without it. |
| Low | A viewer could read the log of the container of a build, which can have the values of its variables. | It needs the permission `secrets.read`. |
| Low | A client that does not read what it receives kept its stream open. | The panel closes it after 20 seconds. |
| Low | An operator could delete the volume of the proxy, with the private keys of the domains, when the proxy was not there. | The volumes of the panel need the permission `host.access`. |
| Low | The cleaning of the builds that did not end deleted anything with their label, which a person can write. | It also looks at the name, which only the panel can use. |
| Low | A Dockerfile could hide the name of an image from the panel with a text that only looked like another one. | The panel reads those texts with the rule of BuildKit. |
| Low | The audit log said that somebody tried to enter a server that does not exist. | Only the ones that exist are there. |

## The additions of v1.0.0

What [the maintainer asked for](adr/0001-product-scope-and-roadmap.md) entered after that review: the email as the user, projects, ports in use, outdated images, sandboxes, agents, and code without a repository. Two more reviews looked at it on the same day, in the same way. They found no way to get access to the server, to read a secret, or to do more than a role or a token allows.

| Severity | Problem | What changed |
|---|---|---|
| Medium | The tool of the agents that reads the log of a container kept all of it in the memory of the panel, and a log has no limit. A viewer could use up the memory of the server. | Only the end stays in the memory, which is what the tool returns. |
| Medium | An uploaded file of 450 KB with thousands of very long names made answers of 379 MB, and an operator could ask for many at once. | The names of an upload add up to 8 MB at most, an answer has up to 256 KB of them, and the panel reads two uploads at once. |
| Medium | The code of a sandbox could stop the process that counts its time. The sandbox stayed until somebody deleted it. | The panel looks at the time each minute and deletes what did not end, and nobody uses a sandbox after its time. |
| Medium | An email went to everybody or to nobody. One address that its server does not accept silenced the alerts of all the others, and each user writes its own. | The others receive it, and the page says which problem there was. |
| Low | With news of two servers in the same minute, a user that sees only one of them received nothing. | Each server has its own email for the users. |
| Low | Three uploads that do not advance stopped the uploads of every server. | The limit is for each server. |
| Low | An operator could give another name to a sandbox, so it was a container as any other, and connect it to the applications. | It needs the permission `host.access`. |
| Low | After a move from Git to uploaded code that failed, updating the images of the stack deployed the code that failed. | The panel refuses it, and says why. |
| Low | The list of ports compared each one with all the others. With thousands of ports it used a processor for some seconds. | It only compares the ones with the same number, and names 20 containers at most. |

## What the panel accepts

- **A build can ask for an address from the server.** The instruction `ADD` with an address is done by the engine, in the network of the server. So whoever can deploy from a repository, also with a push to it, can read what a program of the server answers without a password at `127.0.0.1`, or what a cloud provider tells its machines. To refuse `ADD` would not be enough, because an image that the Dockerfile starts from can have one inside, and the panel cannot see it before the build. A program that only listens at `127.0.0.1` needs a password anyway, and the role of operator is for people of trust. This was found by reading how the builders work, and not with a test.
- **An operator runs any image and any command** inside of a container. The kernel and the engine are what keeps it there.
- **Whoever has the session of an administrator has a shell of root**, since v1.2.0 with one click, in [the terminal of the server](adr/0032-terminal-of-the-server.md). Before, they needed a container. The second factor is the best protection. On a server without Docker or Podman, a user of SSH with `sudo` without a password gives it too, because the panel can [install one](adr/0038-install-the-engine.md) there.
- **Whoever has root on the server of the panel**, or its data, has everything that the panel has. The audit log is there too.
- The rest is in the consequences of [the security model](adr/0006-security-model.md) and of the ADR of each feature.

## How to report a problem

Do not open a public issue. The organization explains how to do it in [its security policy](https://github.com/Open-Layer/.github/blob/main/SECURITY.md).
