# Domains and certificates

An application answers with a name, as `https://shop.example.com`, in the place of a port of the server. The panel installs [Caddy](https://caddyserver.com) for it, in a container. It receives the visits of all the domains, and gets and renews their certificates by itself. The decision and its reasons are in [ADR 0013](adr/0013-domains-and-certificates.md).

## What each role can do

| Action | Administrator | Operator | Viewer |
|---|---|---|---|
| Turn the proxy of a server on and off, and change its settings | Yes | No | No |
| Add, change and delete domains and certificates | Yes | Yes | No |
| Give a domain to the panel, or to an application with access to the server | Yes | No | No |
| Give an application a name that the panel has, or had, or bring a certificate for it | Yes | No | No |
| Publish another container on the ports of the proxy, or stop the proxy | Yes | No | No |
| Read the log of the proxy | Yes | Yes | No |
| See the domains and the state of their certificates | Yes | Yes | Yes |

## Turn on the domains of a server

1. Check that nothing else uses the ports 80 and 443 of the server, and that its firewall and the one of its provider let them in.

2. In **Domains**, choose **Turn on**. The panel downloads Caddy and starts it. By asking for certificates, you accept the [agreement of Let's Encrypt](https://letsencrypt.org/repository/).

Each server has its own proxy. It is the container `opendeploy-proxy`, with a volume of the same name that has the certificates. Only an administrator can touch them.

## Add a domain

1. Where you bought the domain, or in its DNS, create an `A` record with the address of the server. For IPv6, an `AAAA` record. For all the names under a domain, use `*`.

2. In the page of the stack or of the container, or in **Domains**, choose **Add a domain**.

3. Write the name and choose where it goes. The port is the one where the application listens inside of its container. The panel suggests it, and it does not have to be open on the server.

4. Choose the certificate:

   | Certificate | When to use it |
   |---|---|
   | Automatic | The usual one. Let's Encrypt gives it for free, and Caddy renews it. The domain has to point to the server first |
   | Yours | You bought one, or the domain has a `*` |
   | Of the proxy itself | Tests and private networks. The browsers warn about it |
   | None | Another proxy in front of this one already has the HTTPS |

The certificate takes some seconds. If it does not come, the card of the domain says why, and Caddy tries again by itself.

With a certificate, `http://` goes to `https://`. To send `www.example.com` to `example.com`, add it as another domain and choose **Another domain** in **Where it goes**.

Once an application has a domain, you can close its port on the server. In a stack, delete its `ports` and deploy it again.

## Certificates of your own

In **Domains**, open **Your certificates** and paste two files in PEM: the certificate, with the ones of who signed it after it, and its private key without a password. The key is stored encrypted, and nobody sees it again.

The panel says when one ends soon. **Replace** puts the new one in its place, and its domains go on without a pause.

## A domain for the panel

An administrator can choose **This panel** in **Where it goes**, on the server of the panel. The browser stops warning about the certificate.

- The panel still answers at its own port. To leave only the domain, set `OPENDEPLOY_BIND=127.0.0.1` in `deploy/.env` and start the panel again.
- Everybody on the Internet reaches the login page then. Use long passwords.
- From then on, only an administrator can give that name to an application, or use the ports of the proxy for something else, also after you delete the domain. The browsers of your users keep their session for it.

## Other ports, or another proxy in front

If something else has the ports 80 and 443, the proxy can use others, in **Other ports, address or authority**. Let's Encrypt only enters by 80 and 443, so what has them has to send there what comes for your domains.

The same place has the address of the server where the proxy listens, and another authority that speaks ACME, as the one of your company, with its root certificate.

## When something does not work

| What the panel says | What to look at |
|---|---|
| The domain does not point anywhere yet | Its record in the DNS. A new one can take some minutes |
| The authority could not enter this server | The firewall, and that the record has the address of this server |
| Another server answered for the domain | An old record, or a service in front of the server, as a CDN |
| The authority gave too many certificates | Let's Encrypt has a limit for each week. Wait, and do not delete the volume of the proxy |
| The application is not running | Its container |
| The proxy is not running | The reason is under the state. The panel puts it back by itself every few minutes |

A `502` or a `503` in the browser means that the proxy works, and the application does not. Check the port of the domain: it is the one of the container, and the application has to listen in every address of it, and not only in `127.0.0.1`.

## What it does not have

- Automatic certificates with `*`. They need the credentials of the DNS.
- Several applications in one domain, with a path for each one.
- A password in front of an application, or limits of visits.
