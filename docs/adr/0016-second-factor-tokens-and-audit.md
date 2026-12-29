# 0016 — Second factor, access tokens and audit log

- Status: Accepted
- Date: 2026-12-28
- Approval: The maintainer approved the three features directly with the roadmap of [ADR 0001](0001-product-scope-and-roadmap.md), and on 2026-12-28 asked to go on until v1.0.0 without a review between versions. **How each one works was decided under that instruction, and waits for the review of the maintainer.**

## Context

v0.8.0 adds two-factor authentication, an audit log, and API keys and access tokens. [ADR 0006](0006-security-model.md) left the three for this version. Whoever enters the panel as an administrator controls all its servers, so a password that somebody else knows is enough to lose them.

## Options

**Second factor**

- **A. Codes of an application (TOTP, RFC 6238).** Every application of codes supports it, it works without the Internet, and the standard library has everything that it needs.
- B. Security keys and passkeys (WebAuthn). They are safer, because a false page cannot use them. They are tied to one domain, and most panels are opened by an address or by `localhost`.
- C. A code by email or by Telegram. It depends on another service, and somebody without it cannot enter.

**Keys of the API**

- **1. Tokens of each user, which can do the same as the user, or less.** When a user is disabled or loses a role, its tokens do too.
- 2. Keys that belong to nobody. They stay when the person that created them leaves.

**Audit log**

- **a. A table in the database of the panel, which the page can filter and download.**
- b. Only the log of the container, as until now. It ends when Docker rotates it, and nobody can look for something in it.

## Decision

A, 1 and a.

**Second factor**

- Each user turns it on in **Settings**: the panel shows a QR code, and the user writes the code of the application to finish, in the next 15 minutes. It needs the password too.
- The panel then gives ten codes that work once each, for whoever loses the phone.
- A login with the correct password and without a code answers that it needs one. A code works once, and for the current 30 seconds or the ones next to them.
- The wrong codes of a user have their own limit, from any address. Six numbers are few, so after five failures the wait grows from 30 seconds to 15 minutes.
- Turning it on ends the other sessions of the user. Turning it off needs the password and a code.
- An administrator can turn off the one of another user. If the only administrator loses everything, `opendeploy admin reset-password` on the server turns it off too, and the panel says it.
- It is optional. The page of the users shows who has it.
- The secret is encrypted in the database. If the key of the data directory is lost, only the codes to recover the access work.
- The QR code is code of the project, and nothing goes to another service to draw it.

**Tokens**

- A user creates one with a name, when it ends, what it can do, and if it is only for one server. What it can do is only see, the same as an operator, or everything that the user can.
- The panel shows it once. The database has only its hash, and its first letters to tell it apart.
- It goes in the header `Authorization: Bearer`. It has no cookie, so another page of the browser cannot use it.
- **A token cannot change who enters the panel:** users, passwords, the second factor and other tokens need a session. Seeing the list of the users is not one of those things.
- **A token for one server does not manage the panel**, also when its user is an administrator: the servers, the places of the backups, the accounts, the notifications, the users and the audit log need one for every server, or a session. One for the server of the panel that can do everything still has the power of root there, and so over the data of the panel.
- A user can have 50 tokens. One can live for ten years at most, or not end.
- A page shows the tokens of the user, with the last time and address of each one. An administrator sees and deletes the ones of everybody.
- A new password that an administrator or the server gives to a user deletes its tokens. The ones of a user who changes its own password stay, because its programs do not know that password.

**Audit log**

- The panel writes who did it, when, from where, on which server, what it was and whether it worked. When a token did it, also which one.
- It has every operation that changes something, the logins, and what the panel refused. A test fails when an operation that changes something is not there.
- It never has passwords, values of variables, or files.
- Only an administrator reads it (`audit.read`), and nobody can change it or delete it from the panel.
- It stays for one year. The page filters it, and downloads it as CSV.
- A problem that repeats in one hour is one entry, with the number of times. After 100 entries of unknown people in one hour, the next ones do not say the address, so they are one too, and nobody fills the disk with them. After 100 problems of one user in one hour, the next ones of that user do not say the address or what they were about.
- A login with the correct password and without the code of the second factor is there when nobody writes the code in the next five minutes: somebody else can have the password.
- A login with a name that does not exist does not say the name: people write their password there by mistake.
- The log of the container still has the same events, for whoever sends it to another place.

## Consequences

- No new dependency.
- Whoever has root on the server of the panel can change its database, and so the audit log. For a copy that the panel cannot change, send the log of the container to another server.
- Without the phone and without the ten codes, a user needs an administrator.
- A false page can ask for the password and for the code at the same time. The passkeys avoid that, and can arrive later next to this.
- A token that somebody else has works until it ends or somebody deletes it. The form suggests 90 days, and one that only sees.
- **A token of an administrator without a limit has the power of root on every server.** The form says it.

## References

- [RFC 6238, TOTP](https://www.rfc-editor.org/rfc/rfc6238)
- [RFC 6750, Bearer tokens](https://www.rfc-editor.org/rfc/rfc6750)
