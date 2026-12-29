# 0015 — Monitoring and notifications

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer chose directly, without a decision issue, a section of notifications where people add and turn on different ways to receive them, and the first three: email (SMTP), Telegram and a generic webhook. The same day the maintainer asked to go on until v1.0.0 without a review between versions. **The rest of this document was decided under that instruction, and waits for the review of the maintainer.**

## Context

v0.8.0 adds the history of the use of the resources, health checks of the applications, alerts and notifications ([ADR 0001](0001-product-scope-and-roadmap.md)). Until now the panel only shows what happens while somebody looks at it.

What the project already has decides a good part:

- The panel measures each server every few seconds ([ADR 0007](0007-distribution-as-a-container.md), [ADR 0011](0011-several-servers.md)), and it can ask Docker how much each container uses. It keeps only the last minutes, in memory.
- There is one binary with SQLite ([ADR 0003](0003-technology-stack-and-dependencies.md)). Another database for measurements would be another service to install, and to protect.
- The panel already knows when a backup, a deployment or a connection fails.

## Options

**Where the history goes**

- **A. SQLite, with less detail as time passes.** It is enough for some servers with some hundreds of containers.
- B. Prometheus or another database of measurements. It is better for large installations, and it is one more service.

**How the panel finds a problem**

- **1. Each minute it looks at how everything is, and compares it with the problems that it already knew.** A problem opens when it is there, and closes when it is not. After a restart, the panel finds again what is still wrong.
- 2. It reacts to each event of Docker and of the panel. It is faster, and an event that is lost leaves an alert open forever.

**What people configure**

- **a. A fixed list of alerts, which work from the start, with a few numbers to change.**
- b. A language to write rules. It can do more, and nobody has an alert until they learn it.

## Decision

A, 1 and a.

**The history**

- Every minute, for each server: processor, memory, and the disk of Docker. For each container: processor and memory.
- One day with a value for each minute, and 30 days with one for every 15 minutes, which has the average and the highest.
- The history of a container belongs to its name, so it goes on when an update creates it again.

**The alerts**

| Alert | When |
|---|---|
| Processor, or memory, of a server | It stays over 90 % for 10 minutes |
| Disk of a server | It is over 85 % |
| A server does not answer | The panel does not enter it, or its Docker does not answer, for 3 minutes |
| A container stopped by itself | It ended with an error, without memory, or it starts again and again |
| A container does not work | Its own health check in Docker says so |
| A health check fails | As many times in a row as the check says |
| A certificate is about to end | One that a health check sees has less than 14 days |
| A backup failed | Until the next one of that plan works |
| A deployment from Git failed | Until the next one of that stack works |

- An administrator turns each one on or off, and changes its numbers. They are for every server.
- An alert has a start and an end, and stays in the history for 90 days. It ends when its problem was gone for 3 minutes, so what comes and goes is not a message each time. One that stays open sends another message each day.
- Whoever can change a server can silence an alert that is open there: it does not notify again until it ends.
- What ends while the panel changes a server, as in a backup that stops its applications, opens no alert. Neither does a container that a person stopped, or that had already stopped before the panel looked for the first time. Docker says in its events who asked for it, and the panel follows them.
- A container that nobody has anymore, and an alert that an administrator turned off, end without a message.

**The health checks**

- A person writes an address, as `https://shop.example.com/health`, and the panel visits it every minute or less often. It can ask for a status, and for a text in the answer. For what is not a web page, the check only opens a connection to a port.
- The panel visits it from its own server, as a person would. So it also checks the name, the proxy and the certificate.
- The page shows how long it took, and how much of the last day and of the last 30 days it worked. It never shows the answer.
- A check never visits the port of the panel at the addresses of its own computer, or the addresses that only its server has, as `127.0.0.1` or the ones where cloud providers give credentials. The panel looks at the address when it opens each connection, so a name that changes, or a redirection, does not go around the rule. The address of a private network needs an administrator: otherwise an operator of one server could look around in the network of another. That permission is only for the name that the administrator wrote, and not for the places where its page sends the panel.
- Each server has 100 health checks at most, and its own turns, so the slow ones of a server do not delay the ones of the others. The ones that had no time are the first ones of the next minute.

**The notifications**

| Way | What it needs |
|---|---|
| Email | A server of SMTP, with its user and password, and who receives it |
| Telegram | The token of a bot, and a chat. The panel finds the chat by itself after somebody writes to the bot |
| Webhook | An address that receives the alerts as JSON. With a secret, each request has a signature |

- An administrator adds as many as needed, and turns each one on and off. Each one says which alerts it receives, of which server, and in which language. A button sends a test.
- What opens or ends in the same minute goes in one message.
- When a message does not go out, the panel tries again for a day, waiting more each time, from one minute to one hour. The page says why it failed.
- The passwords and the tokens are encrypted in the database, the API never returns them, and the log never has them. Whoever changes the server, the user or the address has to write them again. A password never travels without encryption, or to a server of email that does not ask for one.
- A webhook does not follow redirections, and the panel does not show what it answered.

**Permissions**

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| Ways to notify, and which alerts there are (`notifications.manage`) | Yes | No | No |
| Create, change and delete health checks (`checks.manage`) | Yes | Yes | No |
| A health check of an address of a private network | Yes | No | No |
| Silence an alert | Yes | Yes | No |
| See the history, the health checks and the alerts of a server | Yes | Yes | Yes |

## Consequences

- No new dependency. The standard library has SMTP, HTTP and the signature.
- The panel cannot notify that it is itself off. For that, watch it from another place: `/api/v1/health` answers without a session.
- What a server says has limits, because somebody else can control it: the history of 1000 containers, 200 open alerts and the last 10 000 that ended.
- With 100 containers the history uses about 40 MB of the disk of the panel, and it goes in its backups.
- An alert can take up to a minute more than what it says.
- A check from the server of the panel does not say whether the application answers from the rest of the Internet.
- A message has the names of servers and of applications, and it goes through others: a server of email, Telegram, or whoever has the webhook.
- Slack, Discord and others can be added later as another way. The rest does not change.

## References

- [API of the bots of Telegram](https://core.telegram.org/bots/api)
- [RFC 5321, Simple Mail Transfer Protocol](https://www.rfc-editor.org/rfc/rfc5321)
