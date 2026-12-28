# 0014 — Backups

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer chose directly, without a decision issue, that the backups are not encrypted, and that they use rsync, to have more options and to be able to add several places and several types of backups. The same day the maintainer asked to go on until v1.0.0 without a review between versions. **The rest of this document was decided under that instruction, and waits for the review of the maintainer.**

## Context

v0.7.0 adds backups of the volumes, with a schedule, with storage that speaks S3, and with their restoration ([ADR 0001](0001-product-scope-and-roadmap.md)). Until now, whoever wanted a copy had to make it by hand.

What the project already has decides a good part:

- The backend never runs an external program, and it reaches the servers only through Docker ([ADR 0006](0006-security-model.md), [ADR 0011](0011-several-servers.md)). So rsync runs in a container, on the server that has the volumes.
- The image of the panel has only its binary ([ADR 0007](0007-distribution-as-a-container.md)).
- A copy of a volume has what the volume has: databases, passwords and files of people.

## Options

**Where rsync comes from**

- **A. An image that each server builds from Alpine, with the packages of rsync and OpenSSH.** The panel has the Dockerfile. It is the same way in which it builds the code of a repository.
- B. An image of rsync that somebody else publishes. No project of rsync publishes one, and that container reads every volume.
- C. An implementation of rsync in Go. It is a third-party dependency, and none does everything that rsync does.

**How to keep several copies**

- **1. A folder for each copy, where the files that did not change are links to the ones of before** (`--link-dest`). Each folder is a complete copy that any program can read, and only the changes use space.
- 2. One folder that is always the last copy. It uses the least space, and a mistake that somebody finds the next day is already in it.
- 3. A complete archive each time.

**S3.** rsync cannot write there.

- **a. The panel makes an archive of each volume and sends it, with its own code.** The protocol is HTTP with a signature, and the standard library has everything that it needs.
- b. The SDK of Amazon, or another program as rclone in the container.

## Decision

A and a. The person chooses between 1 and 2 for the places of rsync, and S3 always has 3.

**The places**

An administrator adds the places where the copies go. One is for every server, or only for one.

| Place | What it needs |
|---|---|
| Another server, over SSH | Its address, a user and a folder. The panel creates a key for that place, and the person adds one line to that server |
| A server of rsync, as many NAS have | Its address, the module, and a user with a password |
| A folder of the server itself, as a disk or a network folder that is mounted there | Its path |
| Storage that speaks S3: Amazon, Cloudflare, Backblaze, MinIO and others | The address, the bucket and its two keys |

- A form tests a place before the first copy, from the server that will use it.
- The keys and the passwords are encrypted in the database. The API never returns them.
- The first time, the panel shows the fingerprint of a server of SSH, and the person accepts it. With another one, no copy goes there.
- The test also finds out what the place keeps of each file: its owner, its special permissions and its attributes. The panel shows it, and copies with it.
- The panel creates the folder of a place when somebody tests or saves it, and never when it copies: a disk that is not mounted does not become a folder of the main one.

**The copies**

- A plan says what to copy: some volumes, a stack with its volumes, its file and its variables, the whole server with every stack and every volume that it has at that moment, or the panel itself.
- The volumes of the panel and of its proxy are never in a copy of volumes. The panel copies its own database in a consistent way, with its keys, and the certificates of the proxy come back by themselves.
- A plan can leave files out, with the patterns of rsync, limit its speed, and compress what it sends.
- It runs by hand, or every hour, day, week or month, at the time of the person. If the panel was off at that time, it runs when the panel comes back.
- It keeps the last ones, as many as the person says, and deletes the others. It only deletes the folders of its own plan.
- The folder of a plan is only for the user of the place: what a volume has can include programs that nobody else should run.
- **It can stop the containers that use the volumes.** A database that is writing gives a copy that may not work. With rsync the copy is made twice: the first time while everything runs, and the second one, which only has what changed, with the containers stopped. So they stop for seconds. The panel writes in its database which ones it stopped, and starts them also if it stops in the middle.
- One copy runs at a time on each server. The others wait.
- The last thing that a copy writes is a small file, `opendeploy.json`, which says what it has. Without it, the copy is not complete, and the panel does not offer it. The panel keeps its sum, and does not restore the data with a file that somebody changed.

**The restoration**

- A person chooses a copy and which of its volumes come back, over the ones that exist or with another name. The panel stops the containers that use them, and starts them again.
- If a restoration ends in the middle, a volume has only a part of its data. Its applications stay stopped, and the panel says it.
- If the stack of a copy does not exist anymore, the panel creates it again with its file.
- An administrator can look for copies in a place. So another panel, on a new server, restores what the lost one had.
- The copy of the panel itself is restored by hand, with the panel stopped. The guide says how.

**The container of rsync**

- It has the volumes of the copy, only to read, and nothing else of the server. For a folder of the server, also that folder.
- It has only the capability to read the files of any user. To restore, and to write in a folder of the server, the ones to write them with their owner.
- For the rules of the panel it is a container with access to the host: only an administrator can enter it or delete it. It has the key of the place.
- It exists while the copy runs. What a person writes is an argument of rsync or a file, and never part of a command of a shell.
- The panel calls its image by its identifier, and not by its name, so nobody can put another program there.
- While it uses a volume, the volume is for the same people as before. Otherwise each copy would take the volume from the operators.
- It says which panel opened it. A panel that starts deletes the ones that its own copies left, and not the ones of another panel that uses the same server.

**Permissions**

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| Add, change and delete places, and look for copies in them (`destinations.manage`) | Yes | No | No |
| Create copies, run them and restore them (`backups.manage`) | Yes | Yes | No |
| Copy or restore a volume of a container with access to the host, copy the whole server or the panel, and restore what somebody found in a place | Yes | No | No |
| See the copies and their history | Yes | Yes | Yes |

An operator only restores what the history of their server has. A place can have the copies of other servers too. An operator sees the names of the places, and not their addresses.

## Consequences

- No new dependency in the panel. Each server that makes copies with rsync builds one image, of about 25 MB, and needs the Internet for it the first time.
- **The copies are not encrypted.** Whoever reads the place reads everything: the databases, the variables of the stacks, and with the copy of the panel also the key that opens its credentials. The form says it.
- With S3, the data goes through the panel. For another server, it goes from that server to the panel and from there to the storage.
- With SSH, a user that is not root cannot give a file to another owner. rsync writes the owner next to the file then, and reads it from there when it restores.
- The disk of the place has to know owners and links. A disk with the format of Windows does not, and the test says it.
- A copy does not check that the data of an application is good. Restore one from time to time, with another name.

## References

- [Manual of rsync](https://download.samba.org/pub/rsync/rsync.1)
- [Signature of the requests of S3](https://docs.aws.amazon.com/AmazonS3/latest/developerguide/sig-v4-header-based-auth.html)
