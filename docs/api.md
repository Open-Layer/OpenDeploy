# The API

Everything that the panel does goes through its REST API, and other programs can use it too. The page **API** of the panel shows each operation, with its fields and the permission that it needs. [The contract](openapi.json) is an OpenAPI 3.1 document. A panel also serves its own at `/api/v1/openapi.json`, for whoever has a session or a token.

## Start

1. Create [an access token](access.md#access-tokens) in **Settings**, with the least that the program needs.
2. Look for the number of the server. The one of the panel is `1`.

   ```bash
   curl -H "Authorization: Bearer $TOKEN" https://panel.example.com:9700/api/v1/servers
   ```

3. Almost every operation is about one server, which is in its address:

   ```bash
   curl -H "Authorization: Bearer $TOKEN" https://panel.example.com:9700/api/v1/servers/1/containers
   ```

   ```bash
   curl -X POST -H "Authorization: Bearer $TOKEN" https://panel.example.com:9700/api/v1/servers/1/containers/web/restart
   ```

With the certificate that the panel makes for itself, `curl` refuses the connection. [Give it one that the program trusts](../deploy/README.md#the-certificate). Do not turn off that check: whoever is in the middle would get the token.

## Deploy from another program

This writes a stack and starts to deploy it. `PUT` to `/servers/1/stacks/shop` changes it later.

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name": "shop", "file": "services:\n  web:\n    image: nginx:1.29\n"}' \
  https://panel.example.com:9700/api/v1/servers/1/stacks
```

The answer arrives before the deployment ends. `GET /servers/1/stacks/shop/progress` follows it, and `GET /servers/1/stacks/shop` says how it went. To deploy the last commit of a repository, `POST /servers/1/stacks/shop/deploy`.

## Deploy code without Git

First, upload the code. The answer has its hash:

```bash
tar -czf code.tar.gz --exclude .git --exclude node_modules .
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/octet-stream" \
  --data-binary @code.tar.gz https://panel.example.com:9700/api/v1/servers/1/code
```

Then create the stack with it. The first time:

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"name":"shop","file":"services:\n  app:\n    build: .\n    ports: [\"3000:3000\"]\n","repository":{"code":"THE-HASH","message":"First version"}}' \
  https://panel.example.com:9700/api/v1/servers/1/stacks
```

For another version, upload the code again and send the same fields without `name`, with `PUT`, to `/api/v1/servers/1/stacks/shop`. The variables go in `variables`: without them, the stack loses the ones that it had.

## Errors

An answer that is not a `2xx` has a problem in JSON ([RFC 9457](https://www.rfc-editor.org/rfc/rfc9457)):

```json
{
  "type": "about:blank",
  "title": "Not Found",
  "status": 404,
  "code": "container.not_found",
  "detail": "No such container: web",
  "requestId": "…"
}
```

- Decide with `code`, and not with `detail`. The text can change.
- `errors` says which fields of the request are wrong.
- `requestId` is in the log of the panel too.
- A `429` has the header `Retry-After`, with the seconds to wait.
- A server or something else that the token does not reach does not exist for it: the answer is a `404`.
- `auth.session_only` is of the operations about users, passwords and tokens. No token can use them.

## Streams

The logs, the statistics, the events and the progress of a deployment are streams of server-sent events:

```bash
curl -N -H "Authorization: Bearer $TOKEN" "https://panel.example.com:9700/api/v1/servers/1/containers/web/logs?tail=100"
```

- Each event without a name has one value in JSON. The contract describes it in `x-event`.
- An event `problem` has an error, and an event `end` says that nothing else is coming. After any other end, connect again. In a log, `since` with the moment of the last line avoids to lose or repeat one.
- A comment arrives every 15 seconds when there is nothing to say.
- A user can have 24 of them at once. The panel closes the one of who does not read.

The terminal is a WebSocket. The contract explains its messages in the operation `containersTerminal`.

## What only the API has

The templates of applications are not in the interface ([ADR 0035](adr/0035-without-domains-and-catalog.md)). Their operations work as before, and the contract marks them as `deprecated`: do not start to use them.

The interface has [the domains](domains.md) with what most people need. Only the API can do the rest: bring a certificate, use another authority or other ports, give a domain to the panel, or send a domain to another one. This sends `www.example.com` to `example.com`:

```bash
curl -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"host": "www.example.com", "kind": "redirect", "redirect": "example.com", "tls": "automatic"}' \
  https://panel.example.com:9700/api/v1/servers/1/domains
```

## What does not change

A program that works with v1.0.0 works with every version 1.x. For that, it has to ignore what it does not know: an answer can have new fields, a list of values can have new ones, and there can be new codes of errors. [ADR 0018](adr/0018-first-stable-version.md) has the whole rule, and [the changelog](../CHANGELOG.md) says what each version adds.
