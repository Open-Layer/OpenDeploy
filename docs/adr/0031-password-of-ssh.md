# 0031 — Enter a server with a password

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to add a server with a user and a password, and not only with a user and a key. **The details below were decided to do it, and wait for the review of the maintainer.**

## Context

[ADR 0011](0011-several-servers.md) decided that the panel never asks for a password of SSH: it has one key, and a person adds its line to each server. Many providers give a new server with a user and a password, and adding a line to a file is the step where many people stop.

## Options

- **A. The panel keeps the password, encrypted, and enters with it.** It works as people expect, and it changes nothing on the server.
- B. The panel uses the password once, to add its key to `authorized_keys`, and forgets it. It keeps no password. But it writes in a file of the server, which needs a command that changes something, and it fails without a word when that server only accepts passwords for this user.
- C. Only the key, with better instructions.

## Decision

A. The key is still the first option of the form, because it is the best one.

- **Each server has its way to enter**: `key` or `password`. An API client of before says nothing about it, and gets the key.
- **The password is encrypted** with the key of the data directory, as the credentials of the registries, and bound to its server, address, port and user. The API never returns it, and the log and the audit log never have it.
- **Another address, port or user needs the password again.** Otherwise, who edits a server could send its password to a machine of their own.
- **The panel only says the password to a server whose fingerprint somebody knows.** The form asks for the fingerprint first, without entering. A server with another fingerprint never receives it.
- It says it once in each connection. Some servers ask for it as a question of the keyboard: the panel answers one question whose answer would not be seen, and nothing else. A server with a second factor for SSH does not work.
- When a server refuses it, the panel does not try again by itself, as with the key.

## Consequences

- With the data of the panel, somebody has the passwords, and not only a key. The panel and its backups were already as sensitive as the root user of every server ([ADR 0011](0011-several-servers.md)). But people use a password in more than one place, so the guide recommends the key.
- Whoever changes the password on the server has to write it in the panel too.
- Creating another key does not change how the panel enters the servers with a password.
- A server that accepts passwords receives attempts from the whole Internet. The panel does not change the configuration of SSH.

## Supersedes / Superseded by

Changes [ADR 0011](0011-several-servers.md), which said that the panel never asks for a password of SSH.
