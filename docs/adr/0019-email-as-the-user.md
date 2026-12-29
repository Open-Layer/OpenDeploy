# 0019 — The email as the user

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer asked for the user to be an email, so that it is easier to send notifications. **The details below were decided under the instruction to go on until v1.0.0, and wait for the review of the maintainer.**

## Context

A user of the panel had a name, as `ana`, that somebody made up for it. The panel can write emails since v0.8.0, and whoever adds that way to notify had to write again the address of each person. When a person left the team, its address stayed there.

No version was published. After v1.0.0 the API cannot change the name of a field, so it is now or in a second version of the API.

## Options

- **A. The email takes the place of the name.** There is one thing to remember, and the panel knows where to write.
- B. The name stays, and the email is one more field. Each person has two names, and the panel has to say which one to use in each place.

## Decision

A.

**The address**

- It is what a person writes to log in, in capital letters or not. It has the form of an address, with at most 254 characters, and is stored in lower case. The server of the email can have a name without a dot, as the ones of a private network.
- The panel does not write to it to know whether it exists: the first administrator is created before there is any way to send an email. The page says it when somebody changes it.
- The password cannot be the address, nor what is before its `@`.

**Changing it**

- Each user changes its own one with its current password, in the settings, and its sessions stay open. A token of the API cannot do it.
- An administrator changes the one of others, as the name or the role.
- The audit log says the address that each user had when something happened. What happened before keeps the old one.

**The users of before**

- They keep their name, and log in with it until somebody writes their address. The settings and the page of the users say that it is missing.

**The notifications**

- An email goes to users of the panel that somebody chooses in a list, and to other addresses that somebody writes. Whoever adds this way to notify is chosen from the start.
- The panel stores who they are, and not their addresses. It looks for them each time that it sends: a new address receives the next message, and who is disabled or deleted does not receive more.
- The panel does not check that an address exists. When the server of the email refuses one, the others receive the message, and the page of the notifications says what happened.
- A user receives the alerts of the servers where it has a role, and not the ones of the others.

**The API**

- `username` is now `email` in the users, in the setup and in the login. Who did something is `user`, in the audit log, the deployments and the backups. `username` is still the user of a registry, of a server or of a destination.

## Consequences

- The address of a person is in the audit log and in the log of the panel, where the name was. It is a personal datum: only an administrator sees the audit log, and it is deleted by its age.
- Whoever sees a deployment or a backup sees the address of who started it.
- The menu shows the address of who is using the panel, so it is in the screenshots that somebody shares.
- An email that goes to several people has all of them in its receivers, so they see each other.
