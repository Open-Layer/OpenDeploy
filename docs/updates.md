# Outdated images

The name of an image, as `postgres:18`, goes on to another one when its authors correct something. A server keeps the one that it downloaded. The panel says which ones are old, and updates them when you say so. The decision and its reasons are in [ADR 0021](adr/0021-image-updates.md).

## See what is old

Once a day, the panel asks the registries of the images which one has the name now. It downloads nothing.

- In the lists of containers and stacks, the ones that use an old image have **Update available**.
- The page of a container or a stack says when the panel asked. **Check for updates** asks again, only about its images.
- In **Images**, **Updates** has all of them, with who uses each one and when the panel asked. **Check now** asks again.
- An alert can say it too. It is off: an administrator turns it on in **Notifications**, **Alerts**.

Everybody who sees a server sees what is old there. Administrators and operators check and update.

## Update

| What | What happens |
|---|---|
| A container | The panel downloads the image and creates the container again with the same configuration, volumes and networks. If the new one does not start, the one of before comes back |
| A stack | The panel deploys again the file that is deployed, with the newest images. Only the containers whose image changed are created again |

It stops for a moment. The panel never updates anything by itself. For an application with data, [make a copy](backups.md) before.

The container of the panel itself says when it is old, and [this is how to update it](../deploy/README.md#upgrade): with a button, in **Settings**.

## What is not here

- **Another version.** A newer image has the same name and tag as yours. To go from `postgres:17` to `postgres:18`, change the tag, and read before what its authors say: some versions need a change in the data.
- **What you build in the server**, also the images that the panel builds from [your code](git.md). **Build everything again**, in the menu of the stack, starts from the newest images.
- **The images that are named by their digest**, because that name never changes.

A newer image is not a safer one by itself: the panel does not look for vulnerabilities.

## What the panel says

| What it says | What to do |
|---|---|
| **Its registry does not have it, or it is private and needs credentials** | Add the registry in **Registries**, for that server. It is also what an image that somebody built in the server says |
| **Its registry does not accept the credentials** | Write them again in **Registries** |
| **Its registry did not answer the last time** | The panel asks again the next day. Some registries limit the questions of each day |
| **This version of Podman cannot ask for it** | Podman only knows it about the images that exist for several kinds of processor, which are almost all the public ones |
