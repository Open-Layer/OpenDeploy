# 0018 — First stable version

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer approved the scope of v1.0.0 in [ADR 0001](0001-product-scope-and-roadmap.md): performance, a stable API, a security audit and complete documentation. The rule that a stable API needs a new base path to break its clients is of [ADR 0005](0005-rest-api-contract.md). On 2026-12-28 the maintainer asked to go on until v1.0.0 without a review between versions. **The details were decided under that instruction, and all of this document waits for the review of the maintainer.**

## Context

v1.0.0 was going to add no feature, and [0001](0001-product-scope-and-roadmap.md) lists the ones that the maintainer asked for before it. It says what people and programs can trust from then on:

- Until v0.9.0 every version could change the API ([ADR 0005](0005-rest-api-contract.md)). Its names were written during nine versions. The moment when something was created was `created` in an answer and `createdAt` in another one, and `docker` was the name of what can be Podman too.
- The interface was one file with all the pages and the two languages, which every browser downloaded to show the login.
- Each version had its own review of the security. Nobody had looked at the whole panel at once.

## Options

**How the project knows that a change breaks a client**

- **A. A test compares the contract with the one of v1.0.0, which is a file of the repository.** It uses only the standard library, and says what breaks and where.
- B. A tool of others that compares two OpenAPI documents. It is a dependency, and it does not know the fields of the project, as the permission of an operation or the events of a stream.
- C. A person who looks at the change of `docs/openapi.json`. It is easy to miss something.

**What to do with the names that are not good**

- **1. Change them now, once.** No version was published, so nobody has a program that uses them.
- 2. Keep the old ones next to the new ones. The first stable version would start with two names for the same thing.

## Decision

A and 1.

**What is stable in the versions 1.x**

| What | The promise |
|---|---|
| The REST API, at `/api/v1` | A program for v1.0.0 works with every version 1.x |
| The database | Every version opens the one of any version before, since v0.1.0, and copies it first |
| The Compose fields that the panel accepts | They stay |
| The variables of the environment of the panel, and its commands | They stay |
| The templates of the users, and the copies of the backups | They stay readable |

It is not a promise: the pages of the interface, the texts, the names of the containers and the volumes that the panel uses for itself, what its log says, and the Go packages, which are all in `internal`.

**What can change in the API**

- An answer can have new fields, a list of values can have new ones, and an error can have a new code. A client ignores what it does not know.
- A request can have new fields that are optional, and accept more than before.
- There can be new operations.
- Nothing disappears, changes its name or its type, becomes mandatory, has a stricter limit or needs another permission. A test fails when it does. It compares the contract with `internal/api/testdata/v1.0.0.json`, which nobody edits.
- If the security needs an exception, the changelog says it first of all.

**What changed before v1.0.0**

- The moments end in `At`, as `createdAt`, `startedAt` and `finishedAt`. A moment of a series, an event or a line of a log is `at`.
- `engineState` is how the engine of a server is, and `resources` are the counts of the dashboard. Both were `docker`.
- The errors of the engine start with `engine.`, and not with `docker.`.
- A user is an `email`, and `username` is only the user of a registry, of a server or of a destination. Who did something is `user`.
- `project` is a group of the panel. What Docker Compose calls project is `stack`.
- The API answers `image.unsure` when a container with access to the server would start from an image that somebody else could have left there.

**The interface**

- Each page is a file. The browser downloads the one that somebody opens, and the others after that, when it has nothing else to do. It only downloads the language that somebody uses.
- The names of those files change with their content, so a browser keeps them forever. A tab that stayed open during an upgrade can ask for one that is not there anymore: the panel says it, and offers to load the page again.

**The performance**

It was measured, and only what was slow changed:

| What | Before | After |
|---|---|---|
| What a browser downloads to show the login, compressed | 260 kB | 140 kB |

The database did not need changes. With 5 servers, 500 containers, one month of history and 200 000 entries in the audit log, which are 157 MB, the panel reads the history of a container in 2 ms or less, a page of the audit log in 56 ms or less, and writes the minute of 100 containers in 6 ms. It was on the computer of a developer.

**The security**

[The record of the audit](../security-audit.md) has what was reviewed, what was found, what changed, and what the panel accepts.

## Consequences

- A field with a bad name stays until a version 2. The review of a new operation has to look at its names.
- The test knows the shape of the API, and not what it does. An operation that keeps its fields and does another thing breaks its clients too, and only its own tests say it.
- `/api/v2` would live next to `/api/v1` for a while. How long is a decision for that moment.
- Nothing is published. The registry of the image and the release itself need a decision of the maintainer ([ADR 0007](0007-distribution-as-a-container.md)).

## Supersedes / Superseded by

It completes [ADR 0005](0005-rest-api-contract.md).
