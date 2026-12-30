# 0020 — Projects

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer asked to group containers and stacks inside projects. **The details below were decided under the instruction to go on until v1.0.0, and wait for the review of the maintainer.**

## Context

The panel shows the stacks and the containers of a server in two lists. With many of them, nothing says which ones are of the same application, client or team.

Docker Compose calls project what the panel calls stack, and the API had both words for it.

## Options

- **A. A project is a group with a name, in the database of the panel.** It changes nothing in Docker.
- B. A label in the containers and in the stacks. A container has to be created again to change a label, so moving one between projects would restart it.
- C. A project of the whole panel, with things of several servers. A user has a role on each server, so the same project would show different things to each person, and its permission would be of no server.

## Decision

A, and each project is of one server.

- A project has a name and a description, stacks, and containers that are of no stack. A container of a stack goes with its stack.
- Each stack and each container is in one project at most. Putting it in another one takes it out of the first one.
- They are named by their name, as in the rest of the panel. A container that somebody creates again with the same name is still in its project. When the panel deletes one or gives it another name, the project knows it. When somebody deletes it outside of the panel, the project says that it is not there, and a person takes it out.
- Deleting a project deletes nothing of what it has.
- Whoever sees the resources of a server sees its projects, and whoever changes them changes the projects. A project gives no permission.
- In the API, `project` is only this. What was the project of Docker Compose is `stack`, in the containers, the networks and the volumes.

## Consequences

- A project says how its containers are, and does not start or stop all of them at once.
- A project is not a border: its containers reach each other only by the networks that they have.
- An application that is in two servers needs two projects.

## Change of 2026-12-29: a network for each project

The maintainer asked that a new project has its own network. The details wait for the review of the maintainer.

- When somebody creates a project, the panel creates a normal network with its name, as `my-shop` for "My shop". If another network has that name, it gets a number.
- Nothing enters it by itself. When a container goes in the project, the panel offers to connect it, and the form of a container lists it with the others. Since the version after v1.2.0, a container that is created in a project starts with its network: see [ADR 0037](0037-names-inside-a-project.md). The networks of a stack are the ones of its file.
- Another name for the project does not change the one of the network, because its containers would have to leave it.
- The network goes with the project, if no container uses it. Otherwise it stays.
- Without Docker, a project is created without a network, as the ones of before.
