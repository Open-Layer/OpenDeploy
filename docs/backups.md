# Backups

The panel copies the data of your applications to another place, by hand or with a schedule, and brings it back. It uses [rsync](https://rsync.samba.org), and it can also send the copies to a storage of S3. Each copy is one compressed file. The decisions and their reasons are in [ADR 0014](adr/0014-backups.md) and [ADR 0028](adr/0028-one-file-backups.md).

**The copies are not encrypted.** Whoever can read a destination reads the databases of your applications, and the variables of your stacks. With the copy of the panel, also its keys.

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| Add, change and delete destinations, and search for copies in them | Yes | No | No |
| Create plans, run them, and restore and delete copies | Yes | Yes | No |
| Copy or restore a volume of an application with access to the server | Yes | No | No |
| Copy the whole server, or the panel | Yes | No | No |
| See the plans and the history | Yes | Yes | Yes |

## Add a destination

In **Backups**, **Destinations**, choose **New destination** and its type. The panel tests it before it adds it: it writes a small file, reads it and deletes it. The first time, the server builds the program that copies, and it needs the Internet for that.

**A server with SSH.** Any server with Linux, or a NAS, that has rsync.

1. In the other server, create a user for the copies, and install rsync if it is not there: `apt install rsync`, or `dnf install rsync`.

2. In the form, write the address of the server, the user, and a folder that only has copies. The panel creates the folder.

3. Copy the line of **SSH key**, and add it to `~/.ssh/authorized_keys` of that user. Each destination has its own key.

4. Choose **Test**. Compare the fingerprint that the panel shows with the one of the server, which this command writes there:

   ```bash
   ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub
   ```

5. Choose **Add the destination**.

**A server of rsync.** Many NAS have one, as an option of their shared folders. The module is the name of the shared folder. What goes through the network is not encrypted, so use it only in a private network.

**A folder of the server.** As another disk, or a shared folder that is already mounted. It has to exist: when the disk is not mounted, the copy fails, and does not fill the main disk. In the same disk, a copy helps with a mistake, and not when the disk breaks.

**A storage of S3.** Amazon S3, Cloudflare R2, Backblaze B2 and others. Create the bucket and its keys there first. The address is the one of the storage, as `https://s3.eu-west-1.amazonaws.com`, without the bucket.

If your storage needs something more, write it in **Additional flags**, one in each line, with the names of rclone:

| Flag | What it does |
|---|---|
| `--s3-storage-class STANDARD_IA` | The class of the new files |
| `--s3-acl private` | Who can read them |
| `--s3-server-side-encryption AES256`, and `--s3-sse-kms-key-id` | How the storage encrypts them |
| `--s3-force-path-style` | Writes the bucket in the path of the address |
| `--s3-requester-pays` | For a bucket where who asks pays |
| `--s3-chunk-size 64M` | The size of each part, from 5 MB to 1 GB. The panel needs that much memory |
| `--header "x-amz-…: value"`, `--header-upload` | A header of S3 in every request, or only in the new files |

The panel does not run rclone, so a flag that is not here is an error.

## Create a plan

In **Plans**, choose **New plan**.

- **What to copy.** A stack is the usual one: it has its volumes, its file and its variables, so it can come back also when the stack does not exist anymore. **The whole server** has every volume and every stack, also the ones that you create later.
- **Destinations.** Each one gets its own copy. If one fails, the others go on.
- **Schedule.** A line of cron with five fields, always in UTC: minute, hour, day of the month, month and day of the week. The form says what it means and when the next copy is, and has a button for the usual ones. Without a line, the plan only runs by hand. If the panel was off at that time, it copies when it comes back.

  | Line | When |
  |---|---|
  | `0 0 * * *` | Every day at 00:00 UTC |
  | `30 4 * * 0` | Every Sunday at 04:30 UTC |
  | `0 */6 * * *` | Every six hours |
  | `0 0 1 * *` | The first day of each month |

- **How many copies to keep.** Each one uses all its space, so look at the size of the first one.
- **Stop the applications for a moment.** A database that writes while somebody copies it can give a copy that does not work. The panel stops them while it reads their data, and starts them again. With S3, it reads as fast as it sends.

In **More options**, a plan can keep only the last copy, and leave files out (`*.log`, or `/cache/` for the folder `cache` of the root of a volume).

To copy only what one container has, open the container and choose **Backup**: the plan starts with its volumes.

A copy that fails does not delete the ones of before. The history says why it failed.

## Restore a copy

1. In **History**, open the copy and choose **Restore**.

2. Choose the volumes that come back.

3. To look at the data first, choose **Restore them in new volumes**. Without it, **the copy replaces what the volumes have now**, and their applications stop until it ends.

4. If the stack of the copy does not exist anymore, choose it in **Create the stack again**. For a stack from Git, create it again from its repository: the copy only has its data.

If a restoration ends in the middle, a volume can have only a part of its data. Its applications stay stopped, so they do not write on it, and no copy of it runs, so the good ones stay. Restore a copy again. If you know that the data is good, delete that restoration from the history.

If the server starts again in the meantime, Docker starts the applications that have the policy `always`. Stop them before you restore.

A copy that nobody restored is only a hope. Restore one from time to time in new volumes, and look at it.

## Restore on a new server

When a server is lost, another panel can use its copies:

1. [Install](../deploy/README.md#install) the panel on the new server.

2. Add the same destination: the same address, and the same folder or bucket.

3. In the menu of the destination, choose **Search for copies**. The ones that are there appear in the history of the server that you are looking at. Only an administrator can restore them.

4. Restore each stack with its volumes. A stack with access to the server asks for it in the form: allow it only if you trust everybody who can write in that destination.

## Restore the panel

A plan of the type **This panel** copies its users, its settings, its stacks, and the keys that read its credentials. The panel cannot replace itself while it runs, so this is by hand. In the destination, each copy is a folder with the name of the plan and the date in UTC, as `panel-ab12cd34/20261228T030000Z`, and its file `backup.tar.gz` has the folder `panel`.

1. Bring that file to the server, in the folder of the source code of OpenDeploy, and extract it. For example, from a server with SSH:

   ```bash
   rsync copies@backups.example.com:/backups/panel-ab12cd34/20261228T030000Z/backup.tar.gz .
   ```

   ```bash
   (umask 077 && mkdir opendeploy-data && tar -C opendeploy-data --strip-components 1 -xzf backup.tar.gz panel)
   ```

2. Check that it has `opendeploy.db` and `secret.key`:

   ```bash
   ls opendeploy-data
   ```

3. Put them in one file, which only you can read:

   ```bash
   (umask 077 && tar -C opendeploy-data -cf opendeploy-backup.tar .)
   ```

4. Follow [Restore](../deploy/README.md#restore) in the guide of the installation, and then delete `opendeploy-data`, `backup.tar.gz` and `opendeploy-backup.tar`.

On a new server, the plans of the panel wait: a copy of empty volumes would take the place of the good ones. **Backups** says it. Restore the data of the applications first, and then choose **The data is here**.

## Read a copy without the panel

A copy is a folder with two files:

| File | What it is |
|---|---|
| `backup.tar.gz` | Everything. The files of each volume are in `volumes/NAME/`, with their owners |
| `opendeploy.json` | What the copy has, with the files and the variables of its stacks. The panel writes it at the end: a copy without it is not complete |

To extract one volume, as root, so each file has its owner:

```bash
tar -xzpf backup.tar.gz --numeric-owner --xattrs volumes/NAME
```

**The copies of v1.0.0** have the files of each volume in `volumes/NAME/`, or `volumes/NAME.tar.gz` in S3, and the ones of the panel in `panel/`. The panel restores them as the others. In a destination with a user that is not root, the owner of each file is in an attribute of the file: `rsync -aHAX --numeric-ids -M--fake-super`, from another server, brings them back.

## When something does not work

| The panel says | What to do |
|---|---|
| The destination does not accept the user, or its key or password | Check that the line of the key is complete, in the file of the correct user. SSH also refuses the file when others can write in the folder of that user |
| The server of the destination is not the one that you accepted | Somebody installed that server again, or another one answers with its address. Check it before you test the destination again |
| The other server does not have rsync | Install it there |
| The folder of the destination does not exist | The disk is not mounted, or somebody moved the folder. Copies do not create it. To create it again, edit the destination and save it |
| The destination has no space left | Keep fewer copies, or use a larger disk |
| The server has no space for the copy | Before it goes to another server, the file waits in the one that has the volumes. Make room there |
| The panel cannot stop one of the applications | A container that Docker deletes when it stops uses the volume. Stop it, or create the plan without stopping the applications |
| It has now data of who has access to the server | A volume of the plan is used now by an application with access to the server. An administrator has to open the plan and save it |
| The stack needs access to the server, and nobody allowed it | The data came back, and the stack did not. Restore only the stack, and allow it if you trust its file |
| The last restoration of a volume did not end well | Restore the volume again, or delete that restoration from the history if its data is good |
| The server has none of the volumes of the last copy | Somebody deleted the volumes, or they have other names now. If it is right, create another plan, or delete the copies of that one |
| This server is not the one of the last copies | Somebody moved the panel, or installed Docker again. Restore the data if it is not there, and choose **The data is here** |
| Complete, with a warning | The copy is good. Its detail says what happened after it |
