# 0033 — Update the panel with a button

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked for a button that updates OpenDeploy, and that runs the command that it needs. The details below were decided to do it, and the maintainer approved them directly the same day, without a decision issue.

## Context

To update the panel, a person enters the server with SSH and runs the script of [ADR 0026](0026-installer.md) again. That decision said that the panel never updates itself. A panel that nobody updates keeps the errors that a new version corrects.

The panel cannot replace its own container from inside: it ends in the middle.

## Options

- **A. A container that runs the installer on the server.** It is the same command that a person runs, with the same checks, and there is one way to update.
- B. The panel creates the container of the new version by itself. It is a second installer to maintain, and it would not write the files of the first one.
- C. A program that is always on the server, waiting for new versions. It is one more thing with root.

## Decision

A.

- **Nothing changes until an administrator says so.** The panel looks for a new version once a day and shows it, next to its name and in **Settings**. The button says what is going to happen.
- **What it asks.** One question to the page of the last version of the project in GitHub, which sees the address of the panel and its version, and nothing else. A build that is not a version does not ask by itself.
- **The script is the one of the new version.** Its image has it in `/install.sh`. The panel downloads the image `NAME:VERSION`, checks that its label says that version, and reads the file without running anything of the image. Nothing comes from the website.
- **What a person writes is not part of the command.** The version has to be three numbers, and a later one than the one that runs. The name of the image is the one of the panel that runs.
- The container is the one of the terminal of the server ([ADR 0032](0032-terminal-of-the-server.md)), and only gives the script to the shell of the server. With systemd, the script is a service of the server while it works.
- **A version that does not start goes back.** The installer keeps the files of the version of before, and waits until the new one is healthy. If it is not, it puts back the files and the copy of the database that the new version made before changing it, and starts the version of before. It also does it when a person runs the script.
- The next panel says how it ended. When it failed, **Settings** shows the end of what the script said.
- While it works, nobody changes the server of the panel. If something is changing there, as a deployment, the panel asks before going on.
- It needs the permission of the settings of the panel (`settings.manage`), which only an administrator has. A token for one server, or only for sandboxes, does not have it. The audit log says who did it. It is not a tool for the agents of artificial intelligence.
- **It only works in a panel that the script installed.** The others say how to update them by hand.

## Consequences

- The panel stops for some seconds. The applications go on.
- Whoever controls the images of the project controls the panels whose administrator presses the button. It is the same trust as in the installation.
- The first version with the button has to be installed with the script. From then on, the button works.
- What the panel of before wrote after the new version copied the database is lost when it goes back. It is what happened in those seconds.

## Supersedes / Superseded by

Changes [ADR 0026](0026-installer.md), which said that the panel never updates itself.
