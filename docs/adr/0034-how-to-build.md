# 0034 — Choose how the code is built

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked for more ways to build an application, because one that Railpack builds in another platform failed here. The maintainer approved adding Railpack, that it is the first choice for code without a Dockerfile, and that there is no other way for now. The details below were decided to do it, and the maintainer approved them directly on 2026-12-30, without a decision issue.

## Context

Without a Dockerfile, the panel only built code with the Buildpacks of Heroku ([ADR 0012](0012-deployments-from-git.md)), and nobody could choose. Heroku builds a site of static files and then does not know what to start, because its own platform expects a server in the code. The person had to write a Dockerfile.

[Railpack](https://github.com/railwayapp/railpack) is a program of Railway with the MIT license. It looks at the code, and says which tools, commands and files the image needs: its **plan**. It knows more languages than Heroku, and serves a static site by itself. BuildKit builds the plan with an image that is called a frontend.

That frontend does not work on every server of this project:

- It needs an operation of BuildKit that Docker only has when it stores its images in containerd. A new installation of Docker does it, and one that comes from an older version does not.
- Podman has no BuildKit, and no frontends.

## Options

- **A. Railpack only writes the plan, and the panel translates it to a Dockerfile.** It works wherever a Dockerfile works. The panel has to know the format of the plan.
- B. The frontend of Railpack in the BuildKit of the server. It is less code, and it fails on the servers above.
- C. A BuildKit of the panel on each server. It is a container that needs almost every permission of the server, and one more cache.
- D. Only the Buildpacks of Heroku, with a server of static files that the panel adds. It solves one case, and the panel would guess about the code of other people.

## Decision

A.

**What a person chooses**

- The form has a field, **Build with**: the Compose file or the Dockerfile of the code, when it has them, Railpack, and the Buildpacks of Heroku. The first one of that list is the choice of the panel. When only Heroku knows the language, as Scala, it goes before Railpack.
- A stack that exists keeps its way to build until somebody chooses another one. **Change**, in its deployments, has the same field.
- In the API it is `builder` of the repository: `railpack`, `heroku`, or an image of Buildpacks. Without it, everything is as in v1.0.0: the Dockerfile, or Heroku when there is none. So the clients of v1.0.0 do not change ([ADR 0018](0018-first-stable-version.md)).
- With `railpack` or `heroku`, the `Dockerfile` that the panel would find by itself does not count. The one that a Compose file names does.

**How it works**

1. A container with the image of Railpack receives the code and writes the plan.
2. The panel reads the plan and writes a Dockerfile: a stage for each step, and the last one with only the files that the plan puts in the image.
3. The engine builds it as any other Dockerfile, with the same limits, the same log and the same cache.

- The version of Railpack is fixed, with the digest of its image. A new version is a change of the project, and needs its tests again. The plan says which images the build starts from.
- A part of a plan that the panel does not know stops the build, and the log says which one. It is never ignored.
- When nothing says what starts the application, the build fails and says so, with Railpack and with Heroku. Before, the image of Heroku was used and its container ended right away. A service with its own `command` or `entrypoint` does not need it.

**Security**

- Railpack reads files of the code that choose the version of each tool, and one of them can run commands. So the container of the first step has nothing of the server: no volume, no socket, no permission, and a user that is not root. It has the Internet, because it looks for the versions there.
- The commands of the build run where the ones of any Dockerfile do. A stack with access to the server is built without the cache and with images that were just downloaded, as in [ADR 0012](0012-deployments-from-git.md).
- What a plan says is data. The panel writes each value with quotes, checks the names and the paths, and has a test that gives it random plans.
- The values of `args` are only in the stages that build. They do not stay in the history of the image, as they do with a Dockerfile.
- The application runs as root inside of its container, as the images of Railpack do. The ones of Heroku have another user.

## Consequences

- No new dependency in the code nor in the image of the panel. Each server downloads the images of Railpack from `ghcr.io` the first time, about 500 MB, and what the code needs from the Internet: Node.js, Python and the others come from their own projects.
- Some languages are compiled the first time that a server needs them, as Ruby. It can take more than ten minutes, and the cache keeps it for the next build.
- The translation is code of the project. A test has a plan with everything that the panel knows, and another one builds and runs an application on Docker and on Podman. The 137 public examples of Railpack were translated before accepting this decision, and some of each language were built and run.
- What the code says for Railpack works too: `railpack.json`, and its variables in `args`, as `RAILPACK_START_CMD`.

## Supersedes / Superseded by

Changes [ADR 0012](0012-deployments-from-git.md), where the interface did not ask who builds the code.
