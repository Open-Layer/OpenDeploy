# 0040 — More tools for the agents

- Status: Accepted
- Date: 2027-01-02
- Approval: On 2027-01-02 the maintainer used an agent with a real server, and asked for tools that create and edit containers, manage the domains, the volumes, the networks and the images, and restart the server. The maintainer chose that a token says whether it can restart, and that an agent also deletes volumes and reads their files, and approved the plan of this design.

## Context

[ADR 0023](0023-agents.md) gave the agents the tools to deploy applications. With a real server, they were not enough: an agent could not take a port away from a container that is not in a stack, give a name to an application, or put a container in a network.

The API already does all of it. What was missing is a tool for each operation, and a decision about the ones that can do harm.

## Options

For the operations that need care:

- **A. The tools are there, and each one has the limits of this document.** A token chooses what an agent can do.
- B. A confirmation of a person in the panel before each one. The programs of the agents already ask before a tool, and a second question would stop the work until somebody opens the panel.
- C. Only the ones that do no harm. It leaves out what the maintainer asked for.

For restarting a server:

- **A. A box while the token is created.** It is off, and only an administrator sees it.
- B. Any token of an administrator. The ones that exist would get it without anybody saying so.

## Decision

A in both.

**What is new**

- Containers: create one, and change one that is not in a stack.
- Domains: list, add, change and delete them, with the three fields of [ADR 0039](0039-domains-again.md): the name, the application with its port, and whether it has HTTPS. The rest is still only in the API.
- Volumes: list, create and delete them, list their files and read one.
- Networks: list, create and delete them, and put a container in one or take it out.
- Images: download and delete them.
- The server: restart it.

**No tool of these gives access to the server**

- They run without the permission `host.access`, also with the token of an administrator. So the API refuses a container with privileges, with a folder of the server or with its network, as it does for an operator, and there is no second list of rules.
- The same happens with a container, a volume or an application that already has that access: the agent does not change it, read it or give it a name.
- The tools of the stacks do not change. With the token of an administrator that can do everything, a stack that the agent writes can still have that access. The page of the agents does not offer that token.
- The first domain of a server, which installs the proxy, still needs a person who is an administrator.

**What loses data**

- Deleting a volume is always a tool of its own. The ones that delete a stack or a container still keep the volumes, and say so.
- The text of the tool tells the agent to ask the person first. The engine refuses to delete a volume that a container uses.
- The tools do not have the options that force something.

**Restarting**

- It has its own permission, `servers.restart`, which only an administrator has.
- A token that operates has it only when an administrator marks the box. A token that can do everything, for every server, still has what its user has. The others that exist do not get anything.
- It stops working when its user is not an administrator anymore. A token for one server only restarts that one.

**Downloads**

A tool that follows something answers in less than a minute. Downloading an image does not work so, because it stops when nobody listens. That tool waits for the end, up to 30 minutes, and says that it goes on while it does.

## Consequences

- A token that operates, and that already exists, gets the new tools when the panel is updated, except restarting. What it can do in the API does not change: it already could do all of them there.
- An agent that operates can lose data. The advice of [the guide](../agents.md) matters more: the least that it needs, one server, and a program that asks before each tool.
- An agent that reads a file of a volume sends it to the company of its model. The audit log says which file it was.
- An agent sends the whole configuration of a container to change it, with its variables. What it leaves out is gone, and the tool says so.

## Supersedes / Superseded by

Changes what [ADR 0023](0023-agents.md) says about deleting volumes, [ADR 0029](0029-files-of-the-volumes.md) about the agents, [ADR 0030](0030-restart-the-server.md) about its permission, and [ADR 0039](0039-domains-again.md) about the tools for domains.
