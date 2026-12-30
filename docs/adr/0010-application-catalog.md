# 0010 — Application catalog

- Status: Accepted
- Date: 2026-12-27
- Approval: The maintainer approved this decision directly on 2026-12-27, without a decision issue.
- Added on 2026-12-28 after an independent review of the security, and approved by the maintainer directly on the same day, without a decision issue: an administrator confirms the access to the host of a template before it is installed, and its images are downloaded again then.
- Changed on 2026-12-29 by [ADR 0035](0035-without-domains-and-catalog.md): only the API has it. The interface and the agents do not.

## Context

v0.3.0 adds a catalog: preconfigured templates of applications, their installation with one click, and templates of the users of the panel ([ADR 0001](0001-product-scope-and-roadmap.md)). [The roadmap](../ROADMAP.md) left two things to decide first: the format of a template, and where the templates come from.

What the project already has decides a good part:

- v0.2.0 deploys a Compose file with its variables, checks it before it changes anything, and brings the previous containers back when a new one fails ([ADR 0009](0009-docker-compose.md)).
- A template chooses which programs run on the server. Whoever can change a template that an administrator installs can choose what runs with the permissions of that administrator ([ADR 0006](0006-security-model.md)).
- The panel does not connect to any server outside. Only Docker does, to download images.
- As few third-party dependencies as possible ([ADR 0003](0003-technology-stack-and-dependencies.md)).
- Nothing is copied from the catalogs of other projects ([ADR 0002](0002-license-and-reference-policy.md)).

## Options

The public documentation of other panels was read on 2026-12-27, to know which ways exist. Their code and their templates were not.

**Format**

- **A. A Compose file with a block of the panel, `x-opendeploy`.** One text. The block has the name, the description and the questions of the installation. The specification of Compose says that a field that starts with `x-` is ignored, so the file also works with `docker compose`. The panel already accepts those fields. It needs no dependency.
- **B. A Compose file and a second file that describes it.** The same content, in two texts that have to stay together. Sharing a template, or pasting it in the panel, needs both.
- **C. A format of the project.** The questions and the containers in one JSON document. It would be a second language for what Compose already says, with another reader to write and to protect.
- **D. The format of another panel.** Portainer documents one, in JSON, where the template of a stack points to a Git repository. Existing catalogs could be used. The panel would have to download files from Git, which belongs to v0.5.0, and those templates were not written for the rules of this panel. Its documentation has no field for a password that the panel generates.

**Source**

- **1. Inside the binary.** The templates are files of this repository, and each version of the panel brings its own. They pass the same review and the same tests as the code. They work without a connection to other servers. A new template waits for a version of the panel.
- **2. A catalog of the project that the panel downloads.** New templates arrive without a new version of the panel. Whoever controls that place chooses what every panel installs, so the catalog needs a signature, a key that somebody keeps, and a place to publish it. Each panel would tell that place that it exists.
- **3. Any address that an administrator writes.** The largest choice, and the trust goes to people that the project does not know.

## Decision

**Format A and source 1**, and the templates that the administrators write are stored in the database of the panel.

A template becomes a normal stack when somebody installs it. So the catalog does not deploy anything by itself: it fills the file and the variables that v0.2.0 already knows how to deploy, with its access control, its review and its way back.

**A template**

```yaml
services:
  web:
    image: wordpress:7
    restart: unless-stopped
    depends_on:
      db: { condition: service_healthy }
    environment:
      WORDPRESS_DB_HOST: db
      WORDPRESS_DB_USER: wordpress
      WORDPRESS_DB_NAME: wordpress
      WORDPRESS_DB_PASSWORD: ${DB_PASSWORD:?}
    ports:
      - ${ADDRESS:-0.0.0.0}:${PORT:-8080}:80
    volumes:
      - files:/var/www/html
  # The database, with its volume and its health check, goes here.

x-opendeploy:
  title: WordPress
  category: web
  website: https://wordpress.org
  description:
    en: A site or a blog that you edit in the browser.
    es: Un sitio o un blog que se edita en el navegador.
  variables:
    PORT:
      type: port
      opens: http
      label: { en: Port, es: Puerto }
    DB_PASSWORD:
      type: password
      generate: 32
      label: { en: Password of the database, es: Contraseña de la base de datos }
  after:
    en: Open it now. The first person who does creates its administrator.
    es: Ábrelo ahora. La primera persona que entra crea su administrador.
```

- The questions of the installation are the variables of the file. The panel finds them, with their defaults and which ones are required: `${PORT:-8080}` has a default, and `${DB_PASSWORD:?}` needs a value. The block only adds what Compose cannot say: a label, a type, and whether the panel generates the value.
- So **any Compose file is already a template**, also without the block. The panel then shows the names of the variables as they are.
- The types are text, number, port, password, yes or no, address, and a choice from a list.
- A text can be one, or one for each language. The templates of the project have both languages, and a test checks it.
- The parser also looks for variables inside the block, and a `$` there can stop a deployment. So a `$` in the block is an error when the template is saved, and so is a field that the panel does not know.
- `internal/compose` reads the block, because it is the only package that uses the parser.

**Installing**

- The page asks for the name of the stack and the questions of the template, already filled: with the defaults, a port that no container uses, and new passwords. When nothing else is required, installing is one click.
- The browser generates the passwords, with letters and digits, and sends them as variables of the stack. They are stored as the other variables, as plain text ([ADR 0009](0009-docker-compose.md)), and whoever can see the variables of the stack reads them there.
- The page says who can reach each port before it installs anything, and lets the person change it. The databases start with only the server itself. The applications with a page start with everybody who reaches the server, because people install them to open them.
- When the template asks for access to the host, the page says what gives it and an administrator confirms it. The file of a template can come from a stack that an operator wrote, so nobody should give that access without knowing it. The images are downloaded again then, and their names are reserved until the containers exist.
- The stack keeps a copy of the file, with its block, and no link to the template. A newer template never changes what is installed. To update, a person edits the stack or looks for newer images, as with any other.

**Custom templates**

- They are written in the same editor as the stacks, or start from a stack that exists. Only the file is copied, and never the values of its variables.
- They can be copied, downloaded as a file and pasted in another panel. A template of the project cannot change, but a person can start a new one from it.

**Permissions**

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| See the names and the descriptions of the catalog | Yes | Yes | Yes |
| See the file of a template | Yes | Yes | No |
| Install a template without access to the host | Yes | Yes | No |
| Install a template with access to the host | Yes | No | No |
| Create, edit and delete custom templates | Yes | No | No |

- The last row is a new permission, `templates.manage`. An operator who could change a template would only have to wait for an administrator to install it, and it would run with access to the host.
- The file of a custom template can have a password that somebody wrote in it, so a viewer does not see it.
- The templates of the project have no access to the host. A test reads each one with the permissions of an operator.

**The first templates**

An application enters when its image comes from its own project or from the official images of Docker, exists for `amd64` and `arm64`, needs only variables and named volumes, and works over plain HTTP. The panel has no reverse proxy and no certificates for the applications until v0.6.0.

| Group | Templates |
|---|---|
| Databases | PostgreSQL, MariaDB, Valkey |
| Sites and code | WordPress, Gitea |
| Data | Grafana, Metabase, Umami |
| Tools | Adminer, Uptime Kuma |

The images of the ten exist for both platforms: their registry was read on 2026-12-27. Whether each one works as a template is verified when it is written.

| Left out for now | Why |
|---|---|
| Vaultwarden | Its web page requires HTTPS. |
| Ghost | Its documentation asks for HTTPS and a reverse proxy in production. |
| Nextcloud | Its documentation asks for HTTPS when it is reached from the internet. |
| n8n | It sends its cookie only over HTTPS unless that protection is turned off. |
| MinIO | Its repository is archived, and its image is not in Docker Hub anymore. |
| What needs the Docker socket | It has access to the host. |

- An image has the tag of a version, and never `latest`. A database has its major version, because the next one does not open its data by itself.
- The names of the applications say what each template installs. The catalog has no logos, which belong to their projects: it shows an icon of the category.
- The descriptions are written in this project.

**What v0.3.0 does not have**

- A catalog that is downloaded. Option 2 stays possible later, with the same format and a signature.
- Notices of a newer template for an installed application.
- Templates of one container without a stack. A stack with one service does the same.

**Tests**

- Each template of the project is read by the unit tests: the block, the two languages, the versions of the images and the absence of access to the host.
- On a disposable machine, a test installs each one with its defaults and waits until it answers. The ten images are about 3 GB of downloads, so it runs when a template changes and before each version, and not on every change.

## Consequences

- No new dependency, and no new connection to other servers.
- The API adds the operations to read the catalog and to manage the custom templates. Installing uses the operation that creates a stack, so there is one way to deploy, and one place that checks it.
- The project maintains the templates. Their images change on their own, so somebody reviews the versions before each version of the panel. An old panel offers old versions.
- An application with a fault in its image is a fault inside its containers. The catalog says that a template exists and was tested, and not that the application is safe.
- Some applications let the first person who opens them create their administrator. On a server that everybody reaches, that person can be another one. The template says it, and the person can choose that only the server itself reaches the port until then.
- Without HTTPS, what people write in those applications travels in clear text until v0.6.0. The page of the installation says it.
- Docker publishes the ports by itself, and a firewall such as `ufw` does not stop them. The page shows who reaches each port for that reason.
- The texts of the block stay in the file of each stack that is installed.
