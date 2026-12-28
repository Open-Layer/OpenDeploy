# 0022 — Sandboxes

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer asked for sandboxes, so that agents of artificial intelligence can try and deploy things, with the form of another product as the example: a name, an image from a template or another one, limits of processor and memory, a time after which it is deleted, a network that is isolated unless somebody says otherwise, an optional runtime, environment variables, and its use through the API. **The details below were decided under the instruction to go on until v1.0.0, and wait for the review of the maintainer.**

## Context

An agent writes code that nobody read, and needs to run it to know whether it works. On the server where the applications are, that code must not reach them, take all the memory, or stay forever.

## Options

- **A. A container with limits that ends by itself, on the servers that the panel already has.** Nothing has to be installed. It shares the kernel of the server, as every container.
- B. A virtual machine for each one. It is a stronger wall. The panel would have to install and drive another program on every server, and many rented servers cannot run virtual machines.
- C. A service of somebody else. The code and its data would leave the server.

## Decision

A, and with a runtime that adds a second wall when the server has one.

**What a sandbox is**

- A container that the panel creates with a fixed form. Nobody chooses its options: only its name, image, processors, memory, time, network, variables, runtime and one port.
- Its main process waits for the time of the sandbox and ends, and the engine deletes the container. This works also when the panel is stopped.
- The code in it is root there, so it can stop that process. The panel looks at the sandboxes each minute, and deletes the ones whose time ended. If the panel is stopped, such a sandbox stays until the panel is back.
- It has no volume, no path of the server, no log and no network of an application. It cannot get more privileges, its root has fewer capabilities than the one of a normal container, and it has a limit of memory, processors and processes. It is the first that ends when the server has no memory left.
- Without network unless somebody asks for it. With it, two sandboxes do not reach each other. In Docker they are in a network of the panel where the containers are apart. Podman does not have that option, so there each one has a network of its own, isolated from the others.
- A port goes to one of the server that is free, and only the server reaches it unless somebody opens it to everybody.
- The runtimes of the list are the ones that keep a container further from the kernel, as gVisor (`runsc`) and Kata Containers. The panel does not install them.

**Who uses them**

- The permission `sandboxes.use`, which administrators and operators have.
- An access token can have the scope `sandboxes`: it has only that permission, whatever its user can do. It is the one for an agent that only needs to try code.
- Without `resources.write`, as with that token, a user sees only its own sandboxes, uses only the images of the templates, and does not publish a port.
- A server has 20 at once, and 20 commands run at once in all of them.

**How they are used**

- The API opens and closes them, runs a command and answers with its output, and writes and reads files. A command ends after its time, up to ten minutes.
- The command and the files are for the sandbox. The backend runs nothing: the engine starts the program inside the container, as the terminal does.
- The audit log says who opened a sandbox, ran a command or wrote a file. It never has the text of the command, the files or the variables.

## Consequences

- It is a container, not another machine. An error in the kernel of the server can let the code out. For code that somebody hostile wrote, install gVisor and choose it, or use a server where there is nothing else.
- A sandbox with Internet reaches what the server can reach: its private network, the ports that the server publishes, and the address where some providers give data about the machine. The form says it.
- Nothing limits how much disk one uses. Docker can only do it with some file systems. It is free again when the sandbox ends.
- The sandboxes are in the list of the containers. Whoever can create containers can open a terminal in one, and stop it.
- The templates have a version, and a new version of the panel changes them.

## Supersedes / Superseded by

It adds a scope to the tokens of [0016](0016-second-factor-tokens-and-audit.md). The agents of [0023](0023-agents.md) use it.
