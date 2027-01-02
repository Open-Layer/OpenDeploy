# Domains

An application answers with a name, as `shop.example.com`, in the place of a port of the server. Several applications share the ports 80 and 443, and none of them publishes its own.

The panel installs [Caddy](https://caddyserver.com) for it, in the container `opendeploy-proxy` of each server. The decision and its reasons are in [ADR 0013](adr/0013-domains-and-certificates.md) and [ADR 0039](adr/0039-domains-again.md).

## Before the first domain

1. Where you bought the domain, or in its DNS, create an `A` record for each name, with the IP of the server. For IPv6, an `AAAA` record.

2. Open the ports 80 and 443 in the firewall of the server and in the one of its provider. Nothing else can use them.

## Add a domain

While you create a container, a stack or a deployment of code, write its **Domain**. For an application that already exists, open its page and choose **Add a domain**, or do it in **Domains**.

- **Port of the application** is the one inside of the container, as 80. The panel suggests it.
- **HTTPS with Let's Encrypt** is off until you mark it.

The first domain of a server installs the proxy, and only an administrator can add it. After that, an operator can add more.

An application with a domain does not need a port on the server. If it has one, edit the container and remove it in **Ports**, or delete the `ports` of the stack and deploy it again.

## Turn on HTTPS

In the menu of the domain, choose **Turn on HTTPS**. The domain has to point to the server first. Let's Encrypt gives the certificate for free, and the proxy renews it. By asking for it, you accept [its agreement](https://letsencrypt.org/repository/), and the name becomes public.

With HTTPS, `http://` goes to `https://`. Without it, what people write travels without encryption, also their passwords.

## When something does not work

| What you see | What to look at |
|---|---|
| The domain does not point anywhere yet | Its record in the DNS. A new one can take some minutes |
| This server cannot be reached from the Internet | The firewall, and that the record has the IP of this server |
| Another server answers for the domain | An old record, or a service in front of the server, as a CDN |
| Too many certificates were asked for this domain | Let's Encrypt has a limit for each week. Wait, and do not delete the volume of the proxy |
| The domains need the ports 80 and 443 | Another web server. Stop it, or choose other ports for the proxy with the API |
| A `502` in the browser | The port of the domain. The application has to listen in every address of its container, and not only in `127.0.0.1` |
| A `404` in the browser | The name. The proxy does not have it |
| A `503` in the browser | The application. It is stopped, or it is starting |

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| Add the first domain of a server, and turn its proxy off | Yes | No | No |
| Add, change and delete domains | Yes | Yes | No |
| Give a domain to an application with access to the server | Yes | No | No |
| See the domains | Yes | Yes | Yes |

## What only the API has

[The API](api.md) can also bring a certificate of yours, as for `*.example.com`, use another authority or other ports, send a domain to another one, and give one to the panel. Those domains are in **Domains** too, where you can delete them.

## What it does not have

- Certificates of Let's Encrypt with `*`. They need the credentials of the DNS.
- Several applications in one domain, with a path for each one.
- A password in front of an application, or limits of visits.
