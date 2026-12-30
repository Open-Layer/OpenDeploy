# Stacks

A stack is an application of several containers that a Compose file describes, as a page with its database. The panel reads the file, downloads the images, and creates the networks, the volumes and the containers in order. The decision and its reasons are in [ADR 0009](adr/0009-docker-compose.md).

## What each role can do

The roles are the ones on the server of the stack. See [Several servers](servers.md).

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| See the stacks and how they are | Yes | Yes | Yes |
| See the file and the variables | Yes | Yes | No |
| Create, edit, deploy, start, stop and delete | Yes | Yes | No |
| Deploy a file with access to the server | Yes | No | No |
| Change or delete a stack that has a container with access to the server | Yes | No | No |

A file has access to the server when it mounts a complete path of the server, uses `privileged`, the network or the processes of the server, devices, more capabilities, or anything else that the [security model](adr/0006-security-model.md) lists.

## Write a stack

1. In **Stacks**, choose **New stack**, and write a name. It cannot change later.
2. Write the Compose file, paste it or open it from your computer.
3. **Show** the variables and write them, if the file uses them, with the format of a `.env` file. The file uses them as `${NAME}`, with the forms of Docker Compose, as `${NAME:-default}`. To give all of them to a service, write `env_file: .env` in it.
4. **Review** says what the deployment does, and changes nothing. If something in the file is wrong, the panel says in which field.
5. **Deploy**.

The file and its variables are plain text in the database of the panel. Protect its [backups](../deploy/README.md#back-up) as you protect the passwords that you write there.

## Update a stack

Edit the file or the variables and deploy again. Only the services that changed get new containers.

- When a new container does not start, or ends with an error in its first seconds, the previous one comes back, and the panel says why.
- A service that is not in the file anymore is deleted. The panel asks first. Its volumes stay. If it has access to the server, only an administrator can take it away.
- **Look for newer images** downloads again the images that the server has, for the tags that move, as `latest`.
- **Versions** has the last text that somebody wrote, the one in use and the one before. Load one of them and deploy it to go back. The data in the volumes do not go back with it.
- A network or a volume cannot change its options. The panel says which one, and stops before changing anything. Give it another name in the file, or delete it first: a volume loses its data then.

## Import a project of Docker Compose

The projects that `docker compose` created on the server are in the list as **Outside of the panel**. You can start and stop them. To edit one, choose **Import** and paste its file and its variables.

The stack takes the containers, the networks and the volumes with their data. Its containers are created again once, so the application stops for a moment. Paths such as `./data` have to be complete first, as `/srv/shop/data`, and then an administrator has to deploy the file.

After that, change the stack only from the panel. `docker compose up` on the server can create its containers again, because the command does not know what the panel did.

## Delete a stack

Its containers and its networks are deleted, with its file and its variables. Its volumes stay with their data, unless you mark **Delete also its volumes**. Nobody can bring them back.

If a container of the stack has access to the server, only an administrator can delete the stack. For anybody else, nothing is deleted.

If a container that is not of the stack uses one of its networks, nothing is deleted, and the panel says which one.

## Group them in projects

A project is a group with a name, for the stacks and the containers of the same application, client or team. In **Projects**, create one and add what belongs to it. You can also choose the project in the form of a new stack, container or deployment of code. It says how everything in it is, and the lists of stacks and containers can show only one project.

What you create inside a project has its name at the start: `mariadb` in the project **PHP** is `php-mariadb`. So each project can have its own database. Inside of a stack the names of the services do not change, and its containers still find each other as `mariadb`. What already exists keeps its name.

A new project has its own network, and the panel offers to connect each container that you add. Its containers do not restart, and deleting a project deletes nothing of what it has. Its network goes with it if nobody uses it. Each one is of one server, and a stack or a container is in one project at most.

## Find a free port

Two containers cannot use the same port of a server at the same time. In **Networks**, **Ports in use** has the ones that the containers publish, also the ones of a container that is stopped, and marks the ones that two of them want. The programs of the server that are not containers are not there.

## What a file can have

The panel never ignores a field. What it does not support is an error with the name of the field. The complete list of what it supports is in [`supported.go`](../apps/server/internal/compose/supported.go).

| It does not work | What to do |
|---|---|
| `build` | It works in a stack [from a repository or from a file with the code](git.md). In the others, use an image that exists. |
| `include`, `extends`, `label_file`, and an `env_file` that is not `.env` | Write everything in one file. The anchors of YAML repeat a part of it. |
| `configs` and `secrets` with `file` | Use `content` or `environment` in a config, and `environment` in a secret. |
| Relative paths, as `./data` | Use a named volume, or a complete path. |
| `deploy.mode: global`, and what is only for a cluster | Use `deploy.replicas` or `scale`. |
| `provider`, `models` and `develop` | Nothing takes their place. |
| `sysctls` of the whole server | Change them on the server. |
| Drivers of `logging` other than `json-file`, `local` and `none` | Use one of them. |
| Labels that start with `com.docker.compose.` | They are for the panel. |

When a service has access to the server, the panel downloads its image again, unless nobody else could have left the one that the server has. For an image that you made there, write `pull_policy: never`.

`secrets` arrive in the container as files in `/run/secrets`. Docker cannot put a file in a container with `read_only: true`, so the two do not work together.

A stack can have 100 services, 200 containers, 1,000 ports and 1,000 variables, and its file 256 KB.
