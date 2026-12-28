# 0024 — Code without Git

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer showed a form of another product where the code of an application can also be a file, and asked for ways for agents of artificial intelligence to deploy and to develop with this system. **How it works was decided under the instruction to go on until v1.0.0, and waits for the review of the maintainer.**

## Context

[0012](0012-deployments-from-git.md) builds the code of a repository. An agent that has just written an application has files and no repository, and creating one, with its account and its token, is a long way for something small. Many people also have their code in a folder, or in a file that somebody sent them.

## Options

- **A. Somebody uploads the code, and it takes the place of the commit.** The panel keeps it, and everything after that is the deployment of 0012: the build, the releases, going back.
- B. The panel has its own server of Git, and people push to it. It is what is best known by who already uses Git, and it is one more way to enter the panel, with its own protocol and its own keys.
- C. Building in a sandbox, and saving the result as an image. The sandboxes have no access to Docker, on purpose.

## Decision

A, with the standard library of Go and no new dependency.

**What arrives**

- A `.zip` or a `.tar.gz` of up to 100 MiB, with up to 1 GiB of files. Or the files one by one, as JSON, which is what the agents use: they write only what changed over the code that is there.
- When everything is inside of one folder, that folder is the main one, as in the files that the providers of Git and the systems make. The history of Git, and what macOS adds, are left out.
- The panel does not extract the code to its disk and never runs it. It reads the file and writes another one that is clean: only files, folders and links, without owners. A path that leaves the main folder, that appears twice or that goes through a link is an error.

**The code is like a commit**

- Its identifier is the SHA-256 of what it has, so the same files are the same code. The dates do not count.
- It never changes. Changing a file makes other code.
- A stack has a repository or an uploaded code, and can go from one to the other. With an uploaded code there is no branch and no automatic deployment.
- The access to the server that the Compose file of the code asks for needs an administrator who accepts it, as the one of a repository.

**Where it is**

- In `/data/code/<server>/`, for the server where it was uploaded, and only for the users who can change applications there. Nobody can use the code of another server.
- The panel keeps the code of the last deployment and of the last five that worked, so a stack can always go back to them. The older deployments leave the list, because without their code nobody can do them again.
- What no stack uses goes away after a day, or before when there are more than ten.
- A server receives three uploads at once, and the panel reads two at once of all the servers. The names of the files of one add up to 8 MB at most.
- It is part of the copy of the panel in [0014](0014-backups.md): no one else has it.

**The API**

- An operation can receive a file as its body, `application/octet-stream`, with its own limit. It is not part of a JSON, so nothing keeps the whole file in memory.

## Consequences

- The disk of the panel grows with the code. Six versions of 100 MiB for one stack are 600 MiB.
- Code with a password in one of its files keeps it in the disk of the panel, in its backups and in the image. The form and the tools say it, and the panel cannot find out.
- Whoever can operate on a server can build anything on it, as they already could with a public repository.
- An agent can write, deploy, look at the log and write again, without Git. That code has no history other than its deployments: for something that matters, a repository is still better.

## Supersedes / Superseded by

It adds a source to [0012](0012-deployments-from-git.md) and tools to [0023](0023-agents.md).
