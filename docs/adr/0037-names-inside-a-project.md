# 0037 — The names inside a project

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to choose the project while something is created, with the name of the project at the start of its name, and approved how it works after reading it. The maintainer approved directly on 2026-12-30, without a decision issue, the details that only appeared while building it.

## Context

A server has one container with each name, and one stack with each name. Creating `mariadb` a second time fails, and the person has to think of another name. [Projects](0020-projects.md) group what belongs together, but only after it exists.

The name of a service is another thing. The other containers of a stack find it with that name, as `mariadb:3306`, and the variables of an application have it.

## Options

- **A. The name of the project at the start of the name of the stack or of the container.** Two projects can have their own `mariadb`. Nothing inside of the stack changes.
- B. The same, and also in the services. The applications that look for `mariadb` stop finding it, so the panel would have to change their variables too.
- C. Only a number at the end when the name is taken. It avoids the error, and nobody knows of which application `mariadb-3` is.

## Decision

A, and C where there is no project.

- The forms of a container, of a stack and of a deployment of code ask for the project. The page of a project has a button that opens each one with it.
- The start of the name is the name of the project in the characters that a name can have: `PHP` gives `php-`. The form shows it before the field, so the person reads the whole name before creating anything.
- What exists never changes its name, also when its project does.
- With a name that is taken, with a project or without it, the form offers the next one that is free, as `mariadb-2`.
- A container starts with the network of its project. A stack has the networks of its file.
- A new volume of a container gets the start of the name too, unless it already has it. One that exists is used as it is written, and the form says which container already uses it, because two databases that write in the same place damage it.
- The forms also say when something uses a port. The names do not solve that: two databases that publish 3306 still need two ports.
- The API does not change a name. `project` in `POST /containers` and `POST /stacks` only says where what is created goes, and `prefix` of a project is how its names start. A program writes the name that it wants.

## Consequences

- Entering a project gives access to nothing more. Creating in one needs the same permission as adding to it.
- A name of a project that has no letter or number of a name, as `数据`, has no start. Its containers have the name that the person writes.

## Supersedes / Superseded by

Completes [ADR 0020](0020-projects.md).
