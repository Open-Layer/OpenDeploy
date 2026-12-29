# Application catalog

The catalog has applications that you install in one step. Each one is a template: a Compose file with a description, which the panel turns into a form. What you install is a [stack](stacks.md), as any other. The decision and its reasons are in [ADR 0010](adr/0010-application-catalog.md).

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| See the applications of the catalog | Yes | Yes | Yes |
| See and download the file of a template | Yes | Yes | No |
| Install a template | Yes | Yes | No |
| Install a template with access to the server | Yes | No | No |
| Create, edit, copy and delete templates | Yes | No | No |

## Install an application

1. In **Catalog**, choose **Install** in an application.
2. Everything has an answer already: a name, a port that no container uses, and new passwords. Change what you want.
3. **Install**. The page of the stack follows the deployment, says what to do next, and has a button to open the application.

Know this before you install one:

- **Who can reach it.** Docker opens the ports by itself, so a firewall such as `ufw` does not stop them. The databases start with only the server itself, and the applications with a page start with everybody who reaches the server.
- **The first person who opens some applications creates their administrator.** The form says which ones. On a server that everybody reaches, choose **Only the server itself**, open the application through an SSH tunnel, create the administrator, and then change `ADDRESS` in the variables of the stack.
- **Where it goes.** With [several servers](servers.md), the application is installed on the one that the side menu shows.
- **An application starts without HTTPS.** What people write in it travels without encryption until you give it [a domain](domains.md).
- **Access to the server.** The ten applications of the project do not have it. When a template of your own asks for it, the panel says what it asks for and an administrator has to confirm it. Its images are then downloaded again, so nobody without that access can put another one in their place. An image that is in no registry cannot be installed like this: create the stack from its file.
- **The passwords** stay in the variables of the stack, as plain text. Many applications only read them the first time: changing them there later does not change the one of the application.

## The applications

| Application | Port | It keeps its data in |
|---|---|---|
| Adminer | 8080 | Nothing to keep |
| Gitea | 3000, and 2222 for Git over SSH | `data` |
| Grafana | 3000 | `data` |
| MariaDB | 3306 | `data` |
| Metabase | 3000 | `data`, in its PostgreSQL |
| PostgreSQL | 5432 | `data` |
| Umami | 3000 | `data`, in its PostgreSQL |
| Uptime Kuma | 3001 | `data` |
| Valkey | 6379 | `data` |
| WordPress | 8080 | `files`, and `data` in its MariaDB |

They come with the panel, and each version of the panel can bring newer ones. A newer template never changes what you installed.

The tests of the project install each one and wait until it answers. The programs inside belong to their own projects, and OpenDeploy does not review them.

## Update an application

- **Look for newer images** in the file of the stack downloads the last fixes of the same version.
- To go to another version, change the tag of the image and deploy. Read the notes of the application first.
- A database does not open the data of its previous major version by itself. Follow the guide of the database.

## Write a template

An administrator can write one in **Catalog**, **New template**, make a copy of another one, or take the file of a stack with **Save as a template** in its menu. That copies the file and not the values of its variables. The values that the file has by default apply again, so check them. Operators can see it, so check that no password is written in it.

Any Compose file is a template. Its variables are the questions of the form:

| In the file | In the form |
|---|---|
| `${PORT:-8080}` | It has an answer: 8080. |
| `${PASSWORD:?}` | It needs an answer. |
| `${NAME}` | It can stay empty. |

The field `x-opendeploy` is optional, and says what Compose cannot. Docker Compose ignores it, so the file works also with `docker compose`.

```yaml
services:
  web:
    image: nginx:${VERSION:-1}
    restart: unless-stopped
    ports:
      - ${ADDRESS:-0.0.0.0}:${PORT:-8080}:80
    environment:
      TOKEN: ${TOKEN:?}

x-opendeploy:
  title: My site
  category: web
  website: https://example.com
  description:
    en: The site of the team.
    es: El sitio del equipo.
  variables:
    PORT:
      type: port
      opens: http
      label: { en: Port, es: Puerto }
    ADDRESS:
      type: address
      label: { en: Who can reach it, es: Quién puede entrar }
    TOKEN:
      type: password
      generate: 32
      label: { en: Token, es: Token }
  after:
    en: Open it and look at the first page.
    es: Ábrelo y mira la primera página.
```

| Field | What it is |
|---|---|
| `title` | The name of the template, when the form does not have another one. |
| `category` | `web`, `data`, `database`, `tools` or `other`. |
| `website` | An address that starts with `https://` or `http://`. |
| `description` | One sentence about the application. |
| `after` | What to do when it is installed. The page of the stack shows it. |
| `variables` | What the form needs to know about each variable. |

`description`, `after`, `label` and `help` can be one text, or one for each language with `en` and `es`.

Each variable can have:

| Field | What it is |
|---|---|
| `label`, `help` | The name of the question, and a sentence below it. Without a label, the form shows the name of the variable. |
| `type` | `text`, `number`, `port`, `password`, `boolean`, `address` or `choice`. Without one, it is `text`. |
| `generate` | For a `password`: how many letters and digits the panel makes, from 12 to 128. |
| `opens` | For a `port`: `http` or `https`. The stack has a button to open that page. |
| `choices` | For a `choice`: the list of its values. |

A `$` inside `x-opendeploy`, a field that is not in these tables, or a variable that the file does not use, is an error when you save the template.

## Share a template

**Download the file** in the menu of a template gives you one text with everything. In another panel, choose **New template** and open it. Read the file before you install it: it says which images run on your server.
