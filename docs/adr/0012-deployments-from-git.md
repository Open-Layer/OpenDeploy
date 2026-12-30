# 0012 — Deployments from Git

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer chose directly, without a decision issue, that the panel enters the Git providers with an access token that a person pastes once. The same day the maintainer asked to go on until v1.0.0 without a review between versions. **The rest of this document was decided under that instruction, and waits for the review of the maintainer.**

## Context

v0.5.0 deploys applications from Git repositories of GitHub, GitLab and Gitea. It builds them with a Dockerfile, or with Buildpacks when they have none. It deploys them again when somebody pushes, and keeps a history to go back to ([ADR 0001](0001-product-scope-and-roadmap.md)).

What the project already has decides a good part:

- The panel deploys Compose files, replaces only what changed, and brings the previous container back when the new one does not work ([ADR 0009](0009-docker-compose.md)).
- The backend never runs an external program. It reaches Docker only through the official SDK. So it has no `git` command.
- Each new dependency needs a reason ([ADR 0003](0003-technology-stack-and-dependencies.md)).
- Whoever has no access to the host must not get it in another way ([ADR 0006](0006-security-model.md)).
- The Docker of a stack can be on another server ([ADR 0011](0011-several-servers.md)).

## Options

**How the panel enters the provider.** The maintainer chose the first one.

- **An access token.** A person creates it in the provider and pastes it once. The panel lists the repositories, and the person chooses one.
- OAuth, or an application of the provider. The person only clicks, but somebody has to register the panel in each provider first, and the provider has to reach the panel.
- An SSH key for each repository. It works with any Git server, but the person repeats it for each repository, and the panel needs a client of Git.

**How the code arrives**

- **A. The archive of a commit, from the API of the provider.** The three providers give a `.tar.gz` of any commit over HTTPS. The standard library reads it. Git submodules and the files of Git LFS do not come in it.
- **B. A Git library in Go.** Everything that Git has, with a large dependency that reads what a server outside sends.
- **C. A container with `git`.** No dependency in the panel. One more image on each server, which would receive the token.

**What an application is**

- **1. A stack.** Its Compose file says `build:` where the image comes from the repository. Everything that the stacks have works from the first day: databases next to the application, volumes, variables, the review of the access to the host, and the way back.
- **2. Another kind of thing**, with its own pages, its own deployment and its own rules. It would repeat most of the stacks.

**Who builds with a Dockerfile**

- **The Docker of the server**, with the builder that it already has, BuildKit. The other builder of the API of Docker is deprecated.
- A builder in a container of the panel. It needs more access than any other container, and another cache.

**Who builds without a Dockerfile**

- **The phases of Buildpacks, each one in its own container.** It is what their specification describes for whoever does not trust the builder. The code of the application only runs in the phases that do not have the socket of Docker.
- One container that does everything. It is simpler, and the code of the application would run next to the socket of Docker, which is the same as root on the server.

## Decision

An access token, option A, option 1, BuildKit, and the phases of Buildpacks in their own containers.

**The accounts**

- An administrator adds an account: the provider, its address if it is not the public one, and a token. The panel tries it, and shows whose it is.
- The token is encrypted, bound to its provider and its address. The API never returns it.
- Whoever can deploy on a server can choose any repository that the accounts reach. It is the same rule as the one of the private registries. An account with few repositories is the way to limit it.
- A public repository of `github.com`, `gitlab.com` or `codeberg.org` needs no account. Another address needs one, also without a token: otherwise an operator could make the panel ask to any address of its network.
- The panel follows a redirection of a provider only over HTTPS, and never sends the token to another host. What creates or deletes something, as a webhook with its secret, never goes to another host.

**The application**

- A stack can have a repository: the account, the repository, the branch and a folder inside of it.
- `build` works in the Compose file of a stack with a repository, with `context`, `dockerfile`, `target` and `args`. In any other stack it is still an error. A service with `build` gets the image that the panel built. If it also has `image`, the panel puts its own name in that place: each deployment has another one, to go back to it.
- The Compose file is of the panel or of the repository. For the first one, the panel writes a small file, and a person can change it in the editor, to add a database for example. The second one is read again from the repository in each deployment.
- The variables are always of the panel. Nobody has to store a password in the repository.
- The panel looks inside the repository before it asks anything: whether it has a Dockerfile, a Compose file, and the port that the Dockerfile exposes. So the first deployment is choosing a repository and a button.
- Another file or other variables are deployed with the commit that is already deployed. "Deploy the last commit" brings the new code.

**The build**

- The panel downloads the archive to its own volume, with a limit of size, and sends to Docker only the folder that the service needs, without what `.dockerignore` says. It deletes the archive afterwards.
- With a Dockerfile, Docker builds it with its default permissions: without the network of the host and without privileged steps.
- BuildKit does not receive the credentials of the private registries through the API. So the panel downloads the private images that a Dockerfile starts from, and BuildKit finds them on the server.
- Many versions of Docker, as 24 and 29.4, do not download a public image for a build without a session: a connection where BuildKit asks whoever started it. The panel opens one with the HTTP/2 server of the standard library, and answers that it knows nothing. Added on 2026-12-28, when the tests ran for the first time on a server without images.
- The builds of a server share the cache of its Docker, so a build can use a step that another one left there. What a Dockerfile keeps with `--mount=type=cache` is apart for each stack. The arguments that change the builder itself, as `HTTP_PROXY`, are an error in `args`: a step that went through a proxy looks the same in the cache as any other.
- **A stack with access to the host trusts nothing that is already on the server.** Its image is built without that cache. It downloads again the images that its Dockerfile starts from, and nobody else can take their names meanwhile. An image that was built for a stack without that access is not used again: it is built once more.
- The volumes of the builds, whose names start with `opendeploy-build-` and `opendeploy-cache-`, count as the ones of the panel. Mounting one needs the permission for access to the host.
- Without a Dockerfile, the builder is `heroku/builder:24`. It has Node.js, Python, PHP, Ruby, Go, Java, Scala and .NET, for `amd64` and `arm64`. The API accepts another builder. Since [ADR 0034](0034-how-to-build.md), Railpack builds it too, and the interface asks which one. The phases that need the socket of Docker run with the image of the project of Buildpacks, and never with the one of the builder. That image is fixed by its digest.
- Some versions of Docker, as 29.4, only keep a part of an image when another one already has the same layers, and the last phase needs the whole image where the application runs. The panel knows the one of its builder, `heroku/heroku:24`, and downloads it first. With another builder, those versions can fail in that phase, and 29.10 does not. Added on 2026-12-28, for the same reason as the session.
- What comes from the repository has limits, because the panel reads it in its own memory: the size of the archive, how many files it has and how long their paths are, the lines of `.dockerignore`, and what the variables of a Dockerfile can grow to.
- One build runs at a time on each server. The others wait. A build that takes more than one hour ends.
- What a build writes is shown while it runs, and is stored with the deployment, up to 512 KB. It can have a password that somebody printed, so it needs the permission to see the values of the environment variables.

**The access to the host**

- Whoever writes in the repository can write a Compose file that asks for the host. So an administrator who deploys the last commit, goes back to a deployment or chooses another branch has to know it. When the file gives access to the host, and it is not the one that works now, the panel says which access and for which commit, and deploys it only after a yes. The yes is for that commit, because the branch can move meanwhile.
- A file that the person writes in the panel is another matter: they see it there. The review of the stack says the access before the deployment.

**The history**

- Each deployment of a stack with a repository has a number, its commit, who started it, how it ended, its file, its variables and its images.
- The image of the deployment 12 of the service `web` of the stack `shop` is `opendeploy/shop/web:12`.
- Going back to a deployment is another deployment, with the file, the variables and the images of that one. An image that is not there anymore, or that is not the same one, is built again from its commit.
- The panel keeps the last 20 deployments, and the images of the last five that worked. It deletes the older images.

**The automatic deployment**

- Each stack with a repository can have a webhook: an address with a long random part, and a secret. The panel creates it in the provider if the token can do it. Otherwise it shows both, to paste them there.
- GitHub and Gitea sign what they send with the secret, and the panel checks it. GitLab sends the secret itself.
- What a webhook says is only a notice. The panel looks for the last commit of the branch by itself, and does nothing if it already deployed it, also when somebody went back to another one since then. So sending an old notice again changes nothing. There is one exception: when the last deployment is of that commit and it failed, the notice tries it again.
- The panel asks for the branch, and never for a name that can also be the one of a tag.
- A push during a deployment starts another one afterwards, with the last commit. Several pushes count as one. A notice does not hold the stack while the panel waits for the commit.
- The provider sends the notices to the address of the panel, which only an administrator can choose. It is the same one for every stack, and an operator uses it. Otherwise an operator could make a provider of the network send something to any address that it reaches.
- A push that the panel cannot deploy, as the one of a stack with access to the host, stays in the history with its reason.
- A person can ask the provider to accept the certificate that the panel makes for itself. What goes there is a notice, with a signature and without secrets. GitLab is the exception: there the secret itself travels, and somebody in the middle could use it to say that there is a push.
- **An automatic deployment never has access to the host**, not even in a stack that an administrator deployed with it. Whoever can push to the repository is not an administrator of the server. Those stacks are deployed by hand. The text of a push that the panel refuses is only in the history: the next person who deploys the stack does not get it without knowing.
- **An automatic deployment does not start to use what other applications have**: an external network, an external volume, or the namespaces of a container that is not of the stack. It can go on with the ones of the file that works now, because a person deployed it.
- The provider has to reach the panel. Until v0.6.0 gives it a domain and a certificate, the person decides how.

**Permissions**

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| Add, change and delete accounts of Git (`git.manage`) | Yes | No | No |
| See the repositories of the accounts, and deploy one | Yes | Yes | No |
| See the history of a stack | Yes | Yes | Yes |
| See what a build wrote | Yes | Yes | No |

**What v0.5.0 does not have**

- Submodules, Git LFS, and Git servers of another kind.
- Looking for new commits every few minutes, for a panel that the provider cannot reach.
- A preview for each pull request.
- Secrets of a build. An `args` stays in the history of the image, and the guide says it.

## Consequences

- No new dependency. The panel speaks with the three providers with the standard library, and reads by itself the messages of BuildKit.
- The image has one more file: the list of authorities of Mozilla (MPL-2.0), from Alpine Linux. Without it, the panel cannot check the certificate of a provider.
- The panel connects to servers outside for the first time: only to the providers of the accounts, and to the three public ones.
- A build uses the processor, the memory and the disk of the server that runs the applications. Docker does not let the panel limit the memory of BuildKit.
- The first build with Buildpacks downloads about 1 GB.
- Whoever can push to a repository with an automatic deployment chooses what runs in its containers, and sees the variables of the stack from there. They can also use any image that the server already has, and any image of the private registries of the panel, as an operator can.
- A stack with access to the host takes longer to build, because nothing of before is used.
- A container of the panel that has the socket of Docker exists during some seconds of each build with Buildpacks. It runs a program of the project of Buildpacks, which reads what the build wrote.
- The images of the deployments use disk. The panel only deletes the ones that it built.
