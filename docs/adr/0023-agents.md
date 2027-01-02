# 0023 — Agents of artificial intelligence

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer asked for a way for agents of artificial intelligence to develop with this system. **The details below were decided under the instruction to go on until v1.0.0, and wait for the review of the maintainer.**

## Context

An agent, as Claude Code, Codex or the one of an editor, writes an application and then needs to run it. The REST API can do it, but an agent would have to read a contract of thousands of lines, and somebody would have to teach it to each one. These programs already know a protocol for that, the Model Context Protocol (MCP): a server says which tools it has, and the agent calls them.

## Options

- **A. The panel speaks MCP itself, on the same port.** Nothing is installed, and whoever has the panel has it.
- B. A program apart, that the person installs next to the agent and that calls the API. It is one more thing to install, update and publish.
- C. Only a guide, for agents that call the API with commands. Each one would have to find its own way, and most would ask for the token in the text of a command.

The official SDK of MCP for Go would be a new dependency. What the panel needs of the protocol is small: messages in JSON over HTTP, without sessions.

## Decision

A, with code of the project and no new dependency, in `internal/mcp`. The address is `/mcp`.

**A tool is an operation of the API**

- Each tool names an operation, and calling it is a request to the same code that answers the API. The permission, the limits, the checks of the fields and the audit log are the same ones, and there is no second way to do anything.
- The arguments of a tool come from the contract of its operation, so they cannot say something else. The panel does not start when a tool names an operation that does not exist.
- An agent only sees the tools that its token can use.
- It is a list of about 45 tools, and not the whole API. What is about the panel itself is not there: users, tokens, servers, backups, registries, notifications and the audit log.

**What is only for a person**

- Deleting volumes. The tools that delete a stack or a container say that the volumes stay. [ADR 0040](0040-more-tools-for-the-agents.md) changed it: there is a tool for that, and these two still keep them.
- Accepting that an application has access to the server when the file comes from a repository. The person has to look at it in the panel.
- Taking the containers of a project that the panel does not have.

These limits are of the tools. A token that can operate can do it with the API, as its user can.

**Who enters**

- Only an access token, in the header `Authorization`. The cookie of a person never works there, so a page that somebody opens cannot use it.
- The page recommends a token that operates or one that is only for sandboxes, and does not offer one that can do everything.
- The audit log has the name of the token in each thing that the agent did.

**Versions of the protocol**

- `2026-07-28`, which has no sessions, and the two before it, `2025-11-25` and `2025-06-18`, which most programs use today.
- There are only tools. The prompts, the resources and what a server asks to the agent are not needed.

## Consequences

- What a log, a repository or a web page says can try to give orders to an agent. The panel tells the agents that it is data, and it cannot make them obey. The token is what limits the damage: give each agent the least that it needs, and one server.
- An agent that operates can stop, change and delete applications, as an operator can. Its program asks the person before each tool, if the person wants it to.
- The tools that read the file or the variables of a stack give the agent the passwords that are there, and the agent sends them to whoever runs its model. A token that is only for sandboxes does not see them.
- A new operation of the API is not a tool until somebody adds it to the list, with a text for the agents.

## Supersedes / Superseded by

It uses the tokens of [0016](0016-second-factor-tokens-and-audit.md) and the sandboxes of [0022](0022-sandboxes.md). [0040](0040-more-tools-for-the-agents.md) adds tools.
