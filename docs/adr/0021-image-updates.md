# 0021 — Outdated images

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer asked that the panel detects by itself when a container or an image is outdated, and gives the option to update it. **The details below were decided under the instruction to go on until v1.0.0, and wait for the review of the maintainer.**

## Context

An image is downloaded once and stays. Its name, as `postgres:18`, goes on to another image in the registry when there is a correction, and nothing in Docker says it. Whoever runs a panel wants to know it, and to update without writing commands.

## Options

- **A. The engine asks the registry which image has the name now, and the panel compares.** It downloads nothing. The engine already reaches the registries that the server can reach, with the certificates that it trusts.
- B. The panel asks the registries itself. It would need a client for them, with its ways to log in, and the panel would have to reach the private registries of every server.
- C. Look for newer tags, as 19 for who has 18. Each project numbers its versions in its own way, and moving to another one can need a change in the data. A person decides that.
- D. Update by itself. An application can stop working in the night, with nobody there.

## Decision

A. The panel says what is old, and only a person updates.

- An image is old when its registry has another one with the same name and tag. The ones that somebody built in the server, the ones that the panel built from code, and the ones that are named by their digest are not checked.
- The panel asks for each image once a day, and when a person says so. It asks for few at once, because the registries limit the questions. From the page of a container or a stack, a person asks only about its images.
- A registry that does not answer does not make an image old or new: the panel keeps the last answer, and says that the last question failed.
- The question uses the credentials that the registry has in the panel for that server. The answers are stored, and never with the credentials.
- Updating a container downloads the image and creates the container again with the same configuration. The one of before comes back if the new one does not start.
- Updating a stack deploys again the text that is deployed, with the newest images. It never deploys a change that somebody saved and did not deploy. When a stack moved from Git to uploaded code, or back, and that did not work, there is nothing to update until it does.
- A container of a stack of the panel is only updated with its stack. One that has access to the server needs who can give that access, as any change of it.
- The container of the panel says that it is old, and does not update itself: `deploy/README.md` explains how.
- Whoever sees the resources of a server sees what is old, and whoever changes them can check and update.
- A rule of the alerts says that there are newer images. It is off until an administrator turns it on.

## Consequences

- An image that nobody checked says so. After adding a server, the first answers arrive in some minutes.
- The registry learns once a day which images the server has. The one that serves an image already knew it.
- The versions of Podman that exist today only know this about the images for several platforms, which are almost all the public ones. For the rest the panel says that Podman cannot ask for it.
- With the storage of images that Docker uses since its version 29, an image that was built in the server has a digest too. The panel asks for its name, and its registry says that it does not have it.
- A newer image is not a safer one by itself. The panel does not look for vulnerabilities.

## Supersedes / Superseded by

It adds an alert to [0015](0015-monitoring-and-notifications.md).
