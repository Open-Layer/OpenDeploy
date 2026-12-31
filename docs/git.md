# Deployments from Git

The panel takes a repository of GitHub, GitLab or Gitea, or [a file with your code](#code-without-git), builds its image and runs it as a [stack](stacks.md). It can do it again when somebody pushes, and any previous deployment can come back. The decision and its reasons are in [ADR 0012](adr/0012-deployments-from-git.md) and [ADR 0024](adr/0024-code-without-git.md).

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| Add, change and delete accounts of Git | Yes | No | No |
| Choose a repository of the accounts and deploy it | Yes | Yes | No |
| Upload code, and see the one that somebody uploaded | Yes | Yes | No |
| Go back to a deployment, stop one, and turn on the automatic ones | Yes | Yes | No |
| See the history | Yes | Yes | Yes |
| See what a build wrote | Yes | Yes | No |
| Deploy a repository whose file gives access to the server | Yes | No | No |

An operator reaches every repository that the accounts reach. Give the panel a token with few repositories to limit it.

## Add an account

A public repository of GitHub, GitLab or Codeberg needs no account. For the private ones, and for the ones of your own server, an administrator adds an account in **Git**:

1. Choose the server. For GitLab or Gitea in a server of yours, choose **Another one** and write its address. Forgejo works as Gitea.

2. Create a token. The form has a link to the page of the provider that does it. This is what the token needs:

   | Provider | To deploy | To turn on the automatic deployments too |
   |---|---|---|
   | GitHub, a fine-grained token | "Contents", to read | "Webhooks", to read and write |
   | GitLab | `read_api` | `api` |
   | Gitea and Forgejo | `read:user` and `read:repository` | `read:user` and `write:repository` |

   For GitHub, the link already chooses the permissions. In **Repository access**, choose **All repositories**, or the ones that you want: a new token only reads the public ones. A fine-grained token is for one owner, so an organization needs its own.

3. Paste it. The panel tries it, and says whose it is. It is stored encrypted, and nobody sees it again.

A server with a certificate of a private authority needs one more step: mount the certificate of that authority in the container of the panel, as a file in `/etc/ssl/certs/`.

Open the account to see every repository that its token reaches.

**A repository is not in the list.** The token does not reach it. In GitHub, open [your tokens](https://github.com/settings/personal-access-tokens), edit the one of the panel, and add the repository in **Repository access**. It is the same token, so nothing changes in the panel.

## Deploy a repository

In **Stacks**, choose **From code**. Choose the repository, and the branch and the folder if they are not the main ones. The panel looks inside and chooses how to deploy it. **Build with** has the other ways:

| What the folder has | What the panel does |
|---|---|
| `compose.yaml`, or another name of a Compose file | Reads that file again in each deployment |
| `Dockerfile` | Builds it with Docker |
| Something else | Builds it with Railpack |

Without a Dockerfile, there are two that know how to build the code:

| | Railpack | Buildpacks of Heroku |
|---|---|---|
| Languages | Node.js, Bun, Deno, Python, Go, PHP, Ruby, Java, .NET, Rust, Elixir, Gleam, C++, Zig, scripts of the shell | Node.js, Python, Go, PHP, Ruby, Java, Scala, .NET |
| Static sites, as the ones of Vite | Yes | No: the code needs its own server |
| The first time downloads | About 500 MB, and the tools of the code | About 1 GB |
| Who runs the application inside of its container | root | A user without permissions |

- If one of them fails with your code, try the other one: **Change**, in the deployments of the stack, has the same field.
- Railpack reads [`railpack.json`](https://railpack.com) of your code, if you need to change what it does.
- The first build of a language that has to be compiled, as Ruby, can take more than ten minutes. The next ones do not.

Without a Compose file in the repository, the panel writes a small one, and you can change it later in **File**. For example, to add a database:

```yaml
services:
  app:
    build: .
    init: true
    restart: unless-stopped
    env_file: .env
    environment:
      PORT: "3000"
    ports:
      - "3000:3000"
  db:
    image: postgres:19
    restart: unless-stopped
    environment:
      POSTGRES_PASSWORD: ${DB_PASSWORD}
    volumes:
      - data:/var/lib/postgresql
volumes:
  data:
```

- The application has to listen on the port of the form, on every address and not only on `localhost`. It also receives that port in `PORT`.
- The variables are always of the panel, and the application receives all of them. Do not write passwords in the repository.

## Code without Git

An application that is only a folder of your computer does not need a repository. In **Stacks**, **From code**, choose **File** and leave a `.zip` or a `.tar.gz` there. The rest is the same: the panel looks inside, chooses how to build it, and runs it as a stack.

- The file can have up to 100 MiB. Leave out what is built or downloaded, as `node_modules`, and also the secrets: the code stays in the panel and in the image, and the variables are the place for them. The folder `.git` is left out by itself.
- For another version, in **Deployments** of the stack, choose **Upload another version**. The panel keeps the code of the last five that worked, so you can go back to any of them.
- **Deploy again** builds the same code. Nobody pushes to a file, so there is no automatic deployment.
- The stack can go to a repository later: in the same dialog, choose it.

From a terminal, or from another program, with [an access token](access.md):

```bash
tar -czf - --exclude .git --exclude node_modules . | curl --fail -X POST -H "Authorization: Bearer $TOKEN" \
  -H "Content-Type: application/octet-stream" --data-binary @- https://panel.example.com:9700/api/v1/servers/1/code
```

The answer has the `hash` of the code. Creating or changing a stack with that hash in `repository.code` deploys it: [the API](api.md#deploy-code-without-git) has the whole example.

## The field `build`

| Field | What it is |
|---|---|
| `context` | A folder of the repository, from the one of the file |
| `dockerfile` | The path of the Dockerfile, from the context |
| `target` | The stage where the build stops |
| `args` | The values of `ARG`, or the variables of the build with Railpack and Buildpacks. **With a Dockerfile, they stay in the history of the image**, so do not write a password in them. The ones that change the builder, as `HTTP_PROXY`, do not work |

A service with `build` can also have `image`, and the panel uses its own name in its place. It builds no code that comes from another address.

Git submodules and the files of Git LFS do not arrive, because the providers do not put them in the archive of a commit.

## Deploy again, and go back

- **Deploy the last commit** brings the new code of the branch. What did not change is not built again.
- **Build everything again**, in the menu of the stack, does not use what the server already built. It is the way to get the fixes of the images that a Dockerfile starts from.
- Another file or other variables, in **File**, are deployed with the code that is already deployed.
- **Deployments** has the last 20, with their commit and what each build wrote. **Go back** deploys one of them again, with its code, its file and its variables. The images of the last five that worked stay on the server, so going back to them takes seconds. The others are built again from their commit.
- When a build fails, what was running goes on.
- When the Compose file of the repository gives the stack access to the server, and it is not the one that works now, the panel says which access before it deploys it, and an administrator has to accept it. Accept it only if you trust whoever writes in the repository. That image is built without what the server already has, so it takes longer.

A build runs on the server of the stack, and uses its processor and its memory. There is one at a time on each server, and one that takes more than an hour ends.

## Automatic deployment

In **Deployments**, turn it on. The provider tells the panel each time that somebody pushes to the branch, and the panel deploys the last commit.

- The provider has to reach the address of the panel. One that is only open on the server itself, as `localhost`, does not work for GitHub or GitLab. An administrator writes it the first time, and it is the one of every stack from then on: an operator can turn on the automatic deployment of a stack, and cannot choose another address.
- If the panel uses the certificate that it made for itself, mark **Accept the certificate that the panel made for itself**. In Gitea, this has no effect: its administrator chooses it in the configuration of the server.
- When the token cannot create the webhook, the panel shows its address and its secret, to write them in the provider. The type of content is `application/json`, and the only event is the push.

Whoever can push to that branch chooses what runs in the containers of the stack, and can read its variables from there. They can also use the images that the server has, and the ones of the private registries of the panel. So turn it on only for a branch where you trust everybody who can push.

There are two things that a push cannot do, and a person deploys them from the panel:

- Give the stack access to the server. An administrator does it.
- Make the stack use an external network, an external volume, or a container of another application, when the file that works now does not.

## What the panel says

| What it says | What to do |
|---|---|
| **The server of the repository does not accept the token** | It expired, or somebody deleted it. Edit the account and write another one. |
| **The token does not have permission for this** | Give it the permission of the table above, or create the webhook by hand. |
| **There is no such repository or branch, or the account cannot see it** | The providers give the same answer for both. Look at the name, and at the repositories that the token has. |
| **What answers there is not what the panel expected** | The address or the program of the server is another one. |
| **The image could not be built** | The log of the deployment has what the build wrote. |
| **The file gives the stack access to the server, and it is not the one that works now** | Deploy it from the page of the stack: the panel says which access, and you accept it. |
| **A push cannot make the stack use networks, volumes or containers of other applications** | Deploy that commit from the page of the stack, if you want it. |
| **The panel does not know how to build this code** | Railpack or Buildpacks found nothing that they know. Choose the folder where the application is, choose the other one in **Build with**, or add a Dockerfile. |
| **The code does not say what starts the application** | Add it to the code: a script `start` in `package.json`, for example. The log of the deployment has the other places. It can also be `command` in the file of the stack. |
