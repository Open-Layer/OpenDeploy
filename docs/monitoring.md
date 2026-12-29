# Monitoring and notifications

The panel looks at each server every minute. It keeps how much it used, visits the pages that you choose, and tells you when something is wrong. The decision and its reasons are in [ADR 0015](adr/0015-monitoring-and-notifications.md).

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| Add ways to notify, and choose which alerts there are | Yes | No | No |
| Add, change and delete health checks | Yes | Yes | No |
| Add a health check of an address of a private network | Yes | No | No |
| Silence an alert | Yes | Yes | No |
| See the history, the health checks and the alerts | Yes | Yes | Yes |

An operator or a viewer only sees the ones of their servers.

## The history

The dashboard has the processor, the memory and the storage of the server in the last hour, the last day and the last 30 days. The tab **Statistics** of a container has its own.

The line is the average, and its shade reaches the highest value. Where the line breaks, the panel was off, or did not reach the server. The history of a container belongs to its name, so it goes on after an update.

There is nothing to turn on. The panel deletes what is older than 30 days.

## The alerts

They work from the start. **Alerts** shows the problems of now, and the ones of the last 90 days. The menu says how many there are.

| Alert | When |
|---|---|
| Busy processor, little memory left | It stays over 90 % for 10 minutes |
| Little space left | The disk of Docker is over 85 % |
| Server that does not answer | The panel cannot enter it, or its Docker does not answer, for 3 minutes |
| Container that stops | It ends with an error or without memory, or starts again and again. Docker does not always see that the memory was the reason: then the alert only has the code, 137 |
| Container that does not work | Its own health check in Docker fails |
| Health check that fails | As many times in a row as the health check says |
| Certificate that is about to end | A page with a health check has a certificate with less than 14 days left |
| Backup that fails | The last copy to a destination failed |
| Deployment that fails | The last version of a stack from Git did not start |
| Images with a newer one | [Some images are old](updates.md). It is off until an administrator turns it on |

- An administrator changes these numbers in **Notifications**, **Alerts**, and turns off the ones that nobody needs. They are the same for every server.
- A container that a person stops is not a problem, and one that ends well is not either. The panel also ignores what stops while it deploys or copies something in that server.
- An alert ends by itself some minutes after its problem does. If a problem goes on, the panel sends another message each day.
- **Silence** stops the messages of one problem until it ends. The alert stays in the page.

The panel cannot say that it is itself off. To know that, visit `https://YOUR-PANEL:9700/api/v1/health` from another place. It answers without a session.

## Health checks

A health check visits an address from the server of the panel, as a person would. So it also finds a wrong DNS, a proxy that is off and a certificate that ended.

1. In **Health checks**, choose **Add a health check**.

2. Write the address, as `https://shop.example.com/health`. For what is not a page, choose **A port** and write its name and its port, as `db.example.com:5432`.

3. Choose **Try it**. The panel visits it once and says how it went.

4. Choose how often to visit it, and how many failures in a row are an alert.

In **More options** you can ask for a status, or for a text that the page has to have. A page can answer that it is fine and show an error: the text finds that.

A card says how much of the last day and of the last 30 days it worked. **See the history** shows when it failed, and how long it took to answer.

The panel does not visit `127.0.0.1`, the addresses where the providers of servers give credentials, or its own port. To check an application of the same server, use its domain, or the address of the server and the port of the application.

## Receive the alerts

An administrator adds them in **Notifications**. There can be several of each, and each one says which alerts it receives, of which servers, and in which language. **Send a test** tries what you wrote before you save it.

If a message does not go out, the panel tries again for a day. The card says why.

### Email

You need a server of email, with its user and its password. With Gmail and others, the password is one for applications, which you create in the settings of your account.

| Encryption | Usual port |
|---|---|
| STARTTLS | 587 |
| TLS | 465 |
| None | 25. Without a user or a password, only for a server of your network |

It goes to the users of the panel that you choose, and to other addresses that you write. A user receives the alerts of the servers that it can see, at the address that it has when the alert goes out: when somebody changes its email, you do not have to come back here.

### Telegram

1. In Telegram, open **@BotFather**, send it `/newbot` and follow its steps. It gives you a token.

2. Write something to your new bot. To receive the alerts in a group, add the bot to the group and write something there.

3. In the panel, paste the token and choose **Look for the chat**. Choose yours.

For a public channel, add the bot as an administrator of the channel and write its name, as `@alerts`.

### Webhook

The panel sends a `POST` with JSON to the address that you write. Any answer from 200 to 299 is good. It does not follow redirections.

```json
{
  "event": "alerts",
  "sentAt": "2026-12-28T15:04:05Z",
  "text": "shop-web-1 stopped",
  "alerts": [
    {
      "id": 12,
      "moment": "started",
      "kind": "container_stopped",
      "server": 1,
      "serverName": "main",
      "subject": "shop-web-1",
      "facts": { "code": "137", "reason": "memory" },
      "startedAt": "2026-12-28T15:04:00Z",
      "title": "shop-web-1 stopped",
      "text": "It ran out of memory."
    }
  ]
}
```

- `event` is `alerts`, or `test` for a test, which has no alerts.
- `moment` is `started`, `still` or `ended`. The last one has `endedAt` too.
- `kind` is one of `server_cpu`, `server_memory`, `server_disk`, `server_offline`, `container_stopped`, `container_unhealthy`, `check_failed`, `certificate_ending`, `backup_failed` and `deploy_failed`.
- The same message can arrive twice, when the panel did not receive the answer. `id` and `moment` say which one it is.

With **Sign the messages**, two headers prove that a message is of your panel:

- `X-OpenDeploy-Timestamp`: when it was sent, in seconds since 1970.
- `X-OpenDeploy-Signature`: `sha256=` and the HMAC-SHA256, with your key, of the timestamp, a dot and the body.

Compute it over the body as it arrived, before you read the JSON. Refuse a message whose timestamp is of more than some minutes ago.

## What it costs

- With 100 containers, the history uses about 40 MB of the volume of the panel. It is part of the backup of the panel.
- The messages have the names of your servers and of your applications, and go through others: your server of email, Telegram, or whoever has the webhook.
- The passwords, the tokens and the keys are encrypted, and nobody sees them again. If you change the server or the address, write them again.

## When something does not work

| What happens | What to do |
|---|---|
| **Nobody knows the name of this server** | Check how you wrote it. The panel uses the DNS of its server |
| **It does not accept the connection** | Many providers block the port 25. Use 587 with STARTTLS |
| **It does not offer this encryption** | Use STARTTLS with the port 587, or TLS with the port 465 |
| **It does not let anybody log in with a password** | Some servers only do it with encryption: choose STARTTLS or TLS. If it is one of your network that needs no password, leave the user empty |
| **It does not accept the user, the password or the token** | With Gmail and others, create a password for applications. In Telegram, ask @BotFather for the token again |
| **Nobody wrote to the bot in the last day** | Telegram only shows recent messages. Write to the bot and look again. In a group, write a command, as `/start`: a bot does not see the rest of the messages |
| **Another program receives what people write to this bot** | Write the number of the chat by hand, or create another bot |
| The message goes out and does not arrive | Look in the folder of spam |
| A health check fails, and the page works for you | The panel visits it from its server. Check that its firewall lets it out, and that the page does not block servers |
