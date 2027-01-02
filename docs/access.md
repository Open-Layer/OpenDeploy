# Users, second factor, access tokens and audit log

How people and programs enter the panel, and how to know what each one did. The decision and its reasons are in [ADR 0016](adr/0016-second-factor-tokens-and-audit.md), the one about the email is in [ADR 0019](adr/0019-email-as-the-user.md), and the rules of the access in the [security model](adr/0006-security-model.md).

## The email of a user

People log in with their email and a password. The panel writes to that address only when an administrator chooses the user in [a channel](monitoring.md#email).

- **Settings** changes your own email, with your current password. The panel does not check that the address exists: read it twice, because it is what you write the next time that you log in.
- An administrator changes the one of another user in **Users**.
- The users of a version before 1.0.0 log in with the name that they had until somebody writes their email. **Users** says who does not have one.

## Second factor

With it, a login needs the password and a code of six numbers that changes every 30 seconds. Any application of codes works: the ones of Google and Microsoft, or a password manager.

1. In **Settings**, choose **Turn it on** and write your password.
2. Read the QR code with the application, and write the code that it shows. Your other sessions end.
3. Keep the ten recovery codes in a safe place, and not in the phone. Each one works once, in the place of the code of the application. The panel does not show them again.

**Settings** says how many recovery codes are left, and gives new ones. Turning the second factor off needs the password and a code.

**Without the phone and without the codes**, an administrator opens **Users**, and chooses **Turn off the second factor** in the menu of that user. Be sure that it is the user who asks for it. When it is the only administrator, do it [from the server](../deploy/README.md#users-and-access).

If the codes never work, compare the time of the server and of the phone: more than 30 seconds of difference make every code wrong.

## Access tokens

A program uses the API with a token of a user, and not with its password.

1. In **Settings**, choose **New token**. Give it the name of the program, the least that it needs, and a date to end.
2. Copy it. The panel does not show it again.
3. Send it in the header `Authorization`:

   ```bash
   curl -H "Authorization: Bearer $TOKEN" https://panel.example.com:9700/api/v1/servers
   ```

| It can | What it does |
|---|---|
| Only see | The same as a viewer: resources, logs and statistics |
| Operate | The same as an operator: also create, change and delete applications |
| Only sandboxes | Open sandboxes from the templates and work in them. It sees nothing else |
| Everything that its user can | With an administrator, that is the control of all the servers |

- A token never does more than its user. When the user is disabled or loses a role, the token does too.
- It cannot change who enters the panel: users, passwords, second factors and other tokens need a person with a session.
- It can be for only one server. Then it does not manage what is of the whole panel, as the servers, the users or the places of the backups.
- An administrator can let one that operates [restart the server](servers.md#restart-a-server) too. It is a box while the token is created, and it is off.
- The list says when and from where each one was used. An administrator sees and deletes the ones of every user, in **Users**.
- When an administrator or the server gives a user a new password, its tokens are deleted. When the user changes its own password, they stay.

Treat a token as a password: do not write it in a repository. All of them start with `odp_`, so the tools that look for secrets can find them. If somebody else has one, delete it. The page of the API says what each operation needs.

## Audit log

**Audit log** says what each person did, when, from which address, on which server and with which token. It also has what the panel refused, and what failed. Only an administrator sees it.

- It has every operation that changes something, the logins, the terminals, and the files of the volumes that somebody read or downloaded. Seeing something else is only there when the panel refused it.
- It never has passwords, the values of variables, or files.
- The same problem from the same place is one entry for each hour, with the number of times.
- A login with an email that does not exist does not say which one it was: people write their password there by mistake.
- It stays for one year, and nobody can change it in the panel.

**Download CSV** gives a file with what the filters show, up to 20,000 entries. Its names are the ones of the API.

Whoever has root on the server of the panel can change its database, and so the audit log. If you need a copy that nobody there can change, send the log of the container to another server: it has the same events.
