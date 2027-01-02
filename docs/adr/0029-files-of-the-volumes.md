# 0029 — Files of the volumes

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to explore the volumes and see their files. **The details below were decided to do it, and wait for the review of the maintainer.**

## Context

The panel lists the volumes of a server and does not say what is inside. To look at one, a person needs a terminal in a container that uses it. Docker has no operation to read a volume: only a container can.

## Options

- **A. A container for each request, only to read, with that volume and nothing else.** It exists for as long as the answer takes. In a small server, that is about half a second.
- B. A container that stays open while somebody looks. The next folder is faster, and there is a container more to count, to close and to explain.
- C. The containers that already use the volume. A volume that nobody uses has none, and the programs `ls` and `cat` of an image can be missing, or lie.

## Decision

A, with the image and the rules of the containers of the copies ([ADR 0014](0014-backups.md), [ADR 0028](0028-one-file-backups.md)).

- It shows the folders and the files, with their size, date, owner and mode. It shows the text of a file, up to 512 KiB, and downloads a file of any size.
- **It only reads.** The container has the volume without permission to write, no network, no other volume, and no folder of the server.
- It runs two fixed programs, `find` and `head`. The path that a person writes is one argument of them, always inside of the volume.
- **It does not follow links.** A link in a volume can point to anywhere. The panel says where it points, and does not open it.
- A folder shows up to 2,000 entries, and says when it has more. At most 4 containers of these are open at a time on each server.
- **It needs the permission of the terminal** (`containers.exec`), because it gives what the terminal of a container gives: the databases and the passwords that a program keeps. A viewer does not have it.
- A volume of a container with access to the host needs also `host.access`, as everything about it. Nobody opens the volumes of the panel and of its proxy, which have its keys.
- The audit log says who saw or downloaded each file, with the volume and the path, and never with what it had. It does not say who looked at the list of a folder.
- No tool of the agents of artificial intelligence reads the files of a volume. [ADR 0040](0040-more-tools-for-the-agents.md) changed it.

## Consequences

- The first time, a server builds the image, and needs the Internet for that. It takes up to a minute. If that server already makes copies, it has it.
- What a program is writing can be incomplete, as with any program that reads the file of another one.
- To change a file, a person still uses the terminal.
