# First steps

From an empty server to an application and a copy of its data. Each step has its guide for the details.

1. **Install the panel.** Run [the command that installs it](../deploy/README.md#install) on a server with Linux. Open the address that it says, and create the first administrator in the first hour.
2. **Look at the server.** The **Dashboard** shows its processor, its memory and its disk. What already runs in Docker is in **Containers**, and the projects of Docker Compose are in **Stacks**, from where you can [import them](stacks.md#import-a-project-of-docker-compose).
3. **Deploy an application.** In **Stacks**, choose **New stack** to write or paste [a Compose file](stacks.md), or **From code** for [a repository of Git or a `.zip` with your code](git.md). The panel says how the deployment goes, and has a button to open the application.
4. **Give it a name.** Create a record in your DNS with the IP of the server, and write [the domain](domains.md) while you create the application, or in its page. It can have HTTPS.
5. **Keep a copy.** In **Backups**, add [a place](backups.md) that is not that server, and a plan for every day. Try a restoration before you need one.
6. **Know when something fails.** The [alerts](monitoring.md) already work. Add a channel, as an email, so they reach you.
7. **Protect the access.** Turn on [the second factor](access.md#second-factor) of the administrators, and give everybody else the role of operator or viewer. Whoever is an administrator has the power of root on the server.
8. **Keep it up to date.** The panel says [which images are old](updates.md), and updates them when you say so. When there is a new version of OpenDeploy, **Update** appears next to its name.
9. **Add the other servers.** [The panel enters them with SSH](servers.md), and nothing is installed on them.

## What each word means

| Word | What it is |
|---|---|
| Container | An application that runs, apart from the rest of the server |
| Image | What a container starts from. It comes from a registry, or the panel builds it |
| Volume | A folder that Docker keeps for a container. It stays when the container is replaced |
| Project | A group of stacks and containers. It changes nothing in them |
| Sandbox | A container to try code, which ends by itself |
| Stack | Several containers that work together, which one file describes |
| Server | The machine where the containers run. The one of the panel is the first one |

## When something does not work

Each page says what happened and what to do. [This part of the guide](../deploy/README.md#when-something-does-not-work) has the problems of the panel itself.
