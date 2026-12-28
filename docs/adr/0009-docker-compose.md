# 0009 — Docker Compose

- Status: Accepted
- Date: 2026-12-27
- Approval: The maintainer approved this decision, with its nine new modules, directly on 2026-12-27, without a decision issue.
- Added on 2026-12-27, and approved by the maintainer directly on the same day, without a decision issue: what building it settled. These are the limits of a file, `extends` refused in every form, `.env` as the only `env_file`, the options of the logs and of the kernel, the labels that only the panel writes, the fingerprint of a configuration, and the networks and volumes with other options.
- Added on 2026-12-28 after an independent review of the security, and approved by the maintainer directly on the same day, without a decision issue: the limits for the names of the fields and for the default values, two files read at the same time, and `!!binary` refused.

## Context

v0.2.0 adds stacks: applications of several containers that a Compose file describes ([ADR 0001](0001-product-scope-and-roadmap.md)). Docker Engine does not know Compose. Something has to read the file, and create the networks, the volumes and the containers in order.

Three rules of the project limit how:

- As few third-party dependencies as possible, and each one with its reason ([ADR 0003](0003-technology-stack-and-dependencies.md)).
- The backend never runs a shell or an external program ([ADR 0006](0006-security-model.md)).
- The panel looks at the final configuration of each container, and only an administrator can use the options that give access to the host ([ADR 0006](0006-security-model.md)).

## Options

Each option with a library was added to a copy of the panel on 2026-12-27 and measured. The sizes are of the binary for macOS, without debug information.

| Option | Modules in the binary | Size of the binary |
|---|---|---|
| The panel today | 24 | 13.9 MB |
| A. Docker Compose as a library (`docker/compose/v5` 5.8.1) | 107 | 34.6 MB |
| B. The official parser (`compose-spec/compose-go/v2` 2.18.0) | 33 | 16.2 MB |
| C. Only a YAML reader (`go.yaml.in/yaml/v3` 3.0.6) | 25 | 14.1 MB |

- **A. Docker Compose as a library.** The same behavior as the command, and the least code to write. It adds 83 modules. It runs other programs: `git`, the builder and the plugins of Docker, and the providers that a file names. The panel would have to break its rule, and could not check what those programs do. With the versions that it brings today, the scan of known vulnerabilities finds GO-2026-6974.
- **B. The official parser, and code of the project for the rest.** The file means the same as for Docker Compose, because the parser is the one that Docker Compose uses. It adds 9 modules, all with licenses that allow it (Apache 2.0, MIT and BSD). The scan finds no known vulnerabilities. The project writes the part that talks to Docker, on top of what v0.1.0 already has.
- **C. Only a YAML reader, and code of the project for the rest.** It adds one module. The project would also write the variables, the short and long forms of each field, the merges and the validation, and follow the changes of the specification. A mistake there is dangerous: a port that the file keeps on the server itself could be published to everybody.
- **D. The Docker Compose program, in the image or in another container.** No code in the binary. It is an external program with the Docker socket, which creates containers without the access control of the panel.

## Decision

**Option B.** Reading a Compose file is what the rule for dependencies describes: the standard library does not cover it, and writing it in the project would be riskier than importing it.

**Reading a file**

- The parser only reads text. It receives the Compose file and the variables of the stack, and nothing from the environment or the disk of the panel.
- This needs care. With its default options, the parser opens the files that a Compose file names. In the test, `env_file` with the path of a file of the panel returned its content. The panel turns off everything that opens a file: `include`, `extends`, `env_file` and `label_file`. A test checks each one.
- With `include` turned off the parser ignores it without an error. So the panel looks for these fields itself, and refuses the file.
- The only file that `env_file` can name is `.env`, which means the variables of the stack. The panel gives them to the service without opening anything.
- A file has limits, because a few lines can describe gigabytes and nothing stops the parser once it starts: 256 KB of file and as much of variables, 1,000 variables, 100 services, 200 containers and 1,000 ports. There are others for the text that the aliases and the variables repeat, for the names of the fields and for the default values of the variables. The panel reads two files at the same time, and the others wait.
- A text with the tag `!!binary` is an error, because the parser decodes it after the limits.
- What the panel does not support is an error that names the field. It is never ignored.

**What v0.2.0 does not support**

- `build`. Images are built from v0.5.0 on.
- Other files: `include`, `extends`, `label_file`, any `env_file` that is not `.env`, and configs and secrets that come from a file. `extends` is refused also inside the same file, where the anchors of YAML do the same.
- Paths relative to the file, as `./data`. The panel has no folder on the server. Named volumes and complete paths work, and a complete path needs an administrator.
- `provider`, `models` and `develop`.
- The settings of the kernel that are of the whole server, in `sysctls`. Each container has its own `net.*`, `fs.mqueue.*` and some of `kernel.*`, and those work.
- The drivers of the logs that send them to another place, and their options. `json-file`, `local` and `none` work.
- The labels that start with `com.docker.compose.`, because they say which stack something belongs to.

`internal/compose/supported.go` has the complete list of the fields that work, and [the guide of the stacks](../stacks.md) explains it.

**Deploying**

- The panel checks the whole stack before it changes anything: the file, the permissions and the names that are already in use.
- Every container, volume and network of a stack goes through the same access control as the ones of the forms. An operator can deploy a stack that has no access to the host.
- It creates the networks and the volumes, and then the containers in the order of `depends_on`, with its conditions.
- An update only creates again the services that changed. If a new container does not start, the previous one comes back, as when a container is edited.
- To know what changed, each container has a label with a fingerprint of its configuration. It is an HMAC with a key that comes from the key of the panel. A plain hash would let who sees the label try passwords against it.
- A network or a volume that exists with other options stops the deployment before it changes anything. Docker cannot change them, and creating a volume again would delete its data.
- A deployment runs in the background, one at a time for each stack. When the panel stops in the middle, the deployment undoes what it was changing, and the stack says that it was interrupted.
- The containers of a stack change with their stack, and not one by one from the page of the container.
- Deleting a stack keeps its volumes, unless the person asks to delete them too.

**Storage**

- The file and the variables of a stack are in the database of the panel as plain text. The maintainer decided on 2026-12-27 not to encrypt them.
- People write passwords in both, so seeing them in the panel needs the permission to see the values of environment variables.
- The panel keeps the version that was deployed before, to go back to it.

**Stacks from outside the panel**

- The panel puts the labels of Docker Compose on what it creates, and recognizes the projects that the command created. They appear in the list, and can be started and stopped. To edit one, a person imports its file: the stack takes the containers, the networks and the volumes with their data. Its first deployment creates the containers again once, because they do not have the fingerprint.

## Consequences

- The binary grows by 2.3 MB and 9 modules. Dependabot and the scan of known vulnerabilities watch them.
- Who can read the data directory of the panel, or a copy of it, can read the passwords that people wrote in the stacks. The credentials of the registries stay encrypted.
- The project maintains the code that deploys a stack. Some files that work with the command will need changes, and the panel says which field is the reason.
- The parser contains code that could run commands inside a text, in `github.com/mattn/go-shellwords`. The parser does not turn it on: in the test, a command between backquotes stayed as text. A test of the project keeps checking it.
- A person who runs `docker compose up` on the server for a stack of the panel can make the command create its containers again, because the command compares a hash of its own.
- An update of the parser can add fields that open files. The list of supported fields decides, so a new field is refused until the project adds it.
