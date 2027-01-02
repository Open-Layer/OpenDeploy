# Agents of artificial intelligence

A program with an agent, as Claude Code, Codex, Visual Studio Code or Cursor, can use the panel to deploy what it writes, see how it goes, and try code in a sandbox. The panel speaks the Model Context Protocol (MCP) at `/mcp`, and nothing has to be installed. The decisions and their limits are in [ADR 0023](adr/0023-agents.md) and [ADR 0040](adr/0040-more-tools-for-the-agents.md).

## Connect one

1. In **AI agents**, choose **Create a token for an agent**. Give it the least that it needs:

   | It can | For an agent that |
   |---|---|
   | Operate | Deploys applications and repairs them |
   | Only sandboxes | Only tries code. It sees no application |
   | Only see | Looks for the reason of a problem |

   With several servers, choose the one where it works. An administrator can also let a token that operates restart the server.
2. Choose your program in the same page, and copy what it shows.

The page writes the address and the token for you. With the panel in `https://panel.example.com:9700`:

**Claude Code**

```bash
claude mcp add --transport http opendeploy https://panel.example.com:9700/mcp --header "Authorization: Bearer $TOKEN"
```

**Codex**, in `~/.codex/config.toml`:

```toml
[mcp_servers.opendeploy]
url = "https://panel.example.com:9700/mcp"
bearer_token_env_var = "OPENDEPLOY_TOKEN"
```

This one reads the token from a variable of the environment, so the file does not have it. The page of the panel writes the token in the file, which also works.

**Visual Studio Code**, in `.vscode/mcp.json`. It asks for the token the first time:

```json
{
  "inputs": [{ "id": "opendeploy", "type": "promptString", "description": "Token of OpenDeploy", "password": true }],
  "servers": {
    "opendeploy": {
      "type": "http",
      "url": "https://panel.example.com:9700/mcp",
      "headers": { "Authorization": "Bearer ${input:opendeploy}" }
    }
  }
}
```

**Cursor**, in `~/.cursor/mcp.json`:

```json
{
  "mcpServers": {
    "opendeploy": {
      "url": "https://panel.example.com:9700/mcp",
      "headers": { "Authorization": "Bearer ${env:OPENDEPLOY_TOKEN}" }
    }
  }
}
```

Another program needs the address and the header `Authorization: Bearer <token>`.

A file of a project, as `.vscode/mcp.json`, goes to the repository with the rest. Never write a token in one.

## The certificate

These programs refuse a certificate that nobody signed, as the one that the panel makes for itself.

- The best way is [a certificate of yours](../deploy/README.md#the-certificate) for the panel.
- Without one, copy the certificate of the panel from its server to your computer, and compare its fingerprint [as the guide says](../deploy/README.md#the-certificate):

  ```bash
  docker compose -f deploy/compose.yaml cp opendeploy:/data/tls/cert.pem - | tar -xO > opendeploy.pem
  ```

  Claude Code trusts it when it starts with `NODE_EXTRA_CA_CERTS=/path/to/opendeploy.pem`. The name or the address that you use has to be in `OPENDEPLOY_TLS_HOSTS`.

Do not turn off the check of the certificates: whoever is in the middle would get the token.

## What to ask

Say it with your words. For example:

- "Deploy this folder on the server and give me the address."
- "Deploy the last commit of this repository."
- "Why does the stack shop restart all the time?"
- "Run the tests of this folder in a sandbox."
- "Which images are old? Update the ones of the blog."
- "Close the port 3306 of the container mariadb."
- "Give the name shop.example.com to the shop, with HTTPS."

For what is not in a repository, the agent uploads the files, and for each change only the ones that are different. It deploys in the same steps as a person: it checks the Compose file, starts the deployment, waits for it and reads the log if it failed.

## What it can and cannot do

| | |
|---|---|
| Stacks | See, check, create, change, start, stop, go back to a release, delete |
| Repositories | See the accounts and the branches, look at what a repository has, build it and deploy it |
| Code | Upload the files that it wrote, without a repository, change some of them, and deploy them |
| Containers | See them, their logs and what they use; create, change, start, stop and delete them |
| Domains | See, add, change and delete them, with HTTPS or without it |
| Volumes | See, create and delete them, and read their files |
| Networks | See, create and delete them; put containers in them, and take them out |
| Images | See, download and delete them |
| Sandboxes | Open and close them, run commands, write and read files |
| The server | See its resources, the ports in use, the images that are old and the problems. Restart it, only with a token that says so |

- It deletes a volume with its data only with a tool for that, and its text says to ask you first. Deleting a stack or a container keeps the volumes.
- It cannot create or change a container with access to the server, or accept that the code of a repository or of a file has it. With a token of an administrator that can do everything, a stack that the agent writes can have it: do not give that one to an agent. The first domain of a server, which installs the proxy, is also for an administrator in the panel.
- It has no tool for the users, the tokens, the servers, the backups, the registries or the notifications. No token can change who enters the panel. The rest is in [the API](api.md), for the tokens that can do it.
- The audit log says what each agent did, with the name of its token.
- To stop an agent, delete its token in **Settings**.

**Care with what it reads.** The log of an application, a repository or a page can have a text that tries to give orders to the agent. Give it a token that can do little, and let its program ask you before the tools that change something.

An agent sends what it reads to the company of its model. The files of the stacks, their variables and the files of the volumes can have passwords: for an agent that must not see them, use a token that is only for sandboxes.

## For who writes a program

`POST /mcp` receives JSON-RPC messages, one in each request, with `Content-Type: application/json` and the token. It understands the versions `2026-07-28`, `2025-11-25` and `2025-06-18` of the protocol, only with tools and without sessions. A tool that takes long answers with a stream of events that ends with the result.

```bash
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"1"}}}' \
  https://panel.example.com:9700/mcp
```

A program that is not an agent works better with [the API](api.md).
