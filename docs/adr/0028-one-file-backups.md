# 0028 — One file for each backup

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked for a backup that is always one compressed file, without a limit of speed, with a schedule written as cron, in UTC, and with more flags for S3. **The details below were decided to do it, and wait for the review of the maintainer.**

## Context

With v1.0.0, a copy with rsync is a folder with the files of each volume, and a copy to S3 has an archive for each volume ([ADR 0014](0014-backups.md)). A person who opens a destination finds thousands of files, and cannot take a copy to another place without rsync. The schedule asks for the period, the day, the hour and the time zone in four fields.

## Options

**What a copy is**

- **A. One archive with everything, `backup.tar.gz`.** Any computer opens it, and it is moved with one command. Each copy uses its whole space, and is sent whole.
- B. The folders of rsync, as before, with an archive only for whoever asks for it. Two ways to do the same, with two restorations.

**Who reads the volumes**

- **1. A container for each volume, as before, that writes it with tar. The panel puts them together, compresses them and sends them.** No container has two volumes, so the reason of ADR 0014 still counts.
- 2. One container with every volume. It is faster, and a link in one volume could reach another.

**The flags of S3**

- **a. A list of what the panel understands, with the names of rclone.** Many people know them, and storages explain themselves with them.
- b. The program rclone, with any flag. It is one more program in the server, and some of its flags read files or run commands.

## Decision

A, 1 and a.

**The copy**

- A copy is a folder with two files: `backup.tar.gz`, and `opendeploy.json`, which says what the archive has. The archive has `volumes/NAME/` for each volume, `panel/` for the panel, and the same `opendeploy.json` at the end.
- It is always compressed. The panel writes the archive while it reads the volumes, and nothing of it is in the memory of the panel at once.
- For S3 the archive goes to the storage while it is made, in parts. For the places of rsync it waits in the server, in the container that sends it, because rsync needs the whole file. For a folder of the server it is written where it stays.
- `opendeploy.json` is the last one, and a copy without it is not a copy, as before. In a place of rsync, the two get their names when both are complete.
- The archive keeps the owner, the mode, the links, the access lists and the attributes of each file, whatever the place can keep. The sockets are not there: they only work while their program runs.
- **The applications stop while their data is read**, if the plan says it. There is no first pass while they run, because the archive has to be from one moment.
- The container that reads a volume has no network. The one that has the network, or the folder of the server, has no volume.
- The patterns that leave files out mean the same as before.
- The restoration reads the archive once, and writes each volume with its own container. `opendeploy.json` has the sum of each volume, and a volume with another one ends as a restoration in the middle.
- **The copies of v1.0.0 are still restored**, from the folders and from S3. Nothing changes them, and they go away with the number of copies that their plan keeps.

**The schedule**

- It is a line of cron with five fields, always in UTC. It accepts lists, ranges, steps, and the names of the months and of the days. When it limits the day of the month and the one of the week, it runs on both, as cron does.
- The form says what the line means and when the next copy is, and has a button for the usual ones.
- A plan of v1.0.0 goes on at its time and in its zone until somebody saves it.

**The API**

- `schedule` is new, and `every` can also be `cron`. The fields of v1.0.0 still work.
- `bandwidth` and `compress` do nothing now. They stay in the contract, because a client of v1.0.0 sends them ([ADR 0018](0018-first-stable-version.md)).

**The flags of S3**

A place has a list of flags, one in each line: `--s3-storage-class`, `--s3-acl`, `--s3-server-side-encryption`, `--s3-sse-kms-key-id`, `--s3-force-path-style`, `--s3-requester-pays`, `--s3-chunk-size`, and `--header` and `--header-upload` with the headers of S3. The ones that people copy for other storages, as `--s3-no-check-bucket`, are accepted when they ask for what the panel already does. Any other one is an error with its name, and never ignored.

## Consequences

- Each copy uses all of its space and is sent whole. With the copies of v1.0.0, only the changes did. A server with a lot of data that changes little needs more room in its destination.
- The data goes through the panel, also from another server to a third one. Before, that was only so with S3.
- For a place of rsync, the server needs free space for one archive while the copy runs. If there is none, the copy fails and says it.
- The applications stop for as long as it takes to read their data. With S3, that is as long as it takes to send it.
- Whoever has the file of a copy can open it without the panel.
- The image of the copies also has `tar` of GNU and `findutils`.

## Supersedes / Superseded by

It changes these parts of [ADR 0014](0014-backups.md): the folder of each copy with links to the ones of before, the archive of each volume in S3, the two passes, the limit of speed, the choice of compression, and the time zone of a plan.

## References

- [Format of the archives of tar](https://www.gnu.org/software/tar/manual/html_node/Formats.html)
- [Flags of rclone for S3](https://rclone.org/s3/)
