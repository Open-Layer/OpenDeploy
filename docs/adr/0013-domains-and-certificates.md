# 0013 — Domains and certificates

- Status: Accepted
- Date: 2026-12-28
- Approval: On 2026-12-28 the maintainer chose Caddy directly, as a container that the panel installs and configures, without a decision issue. The same day the maintainer asked to go on until v1.0.0 without a review between versions. **The rest of this document was decided under that instruction, and waits for the review of the maintainer.**
- Changed on 2026-12-29 by [ADR 0035](0035-without-domains-and-catalog.md): only the API has it. The interface and the agents do not.
- Changed on 2027-01-01 by [ADR 0039](0039-domains-again.md): the interface has the domains again, with another design.

## Context

v0.6.0 gives a domain to an application, with a certificate that renews itself ([ADR 0001](0001-product-scope-and-roadmap.md)). Until now, an application is reached with a port of the server, without HTTPS.

What the project already has decides a good part:

- The panel only talks to Docker, on its own server and on the others ([ADR 0011](0011-several-servers.md)). It opens no other connection to them.
- Each stack has its own network, and the applications do not see each other ([ADR 0009](0009-docker-compose.md)).
- Whoever has no access to the host must not get it in another way ([ADR 0006](0006-security-model.md)).

## Options

**The proxy.** The maintainer chose the first one.

- **Caddy.** One container. It asks for the certificates and renews them by itself, and takes a complete configuration in JSON.
- Traefik. It reads its configuration from the labels of the containers, so it needs the socket of Docker, or another copy of it.
- Nginx, with another program for the certificates.

**How the proxy reaches the applications**

- **A. The proxy enters the network of each application that has a domain.** The containers of the application do not change, and two applications still do not see each other.
- B. The applications enter a network of the proxy. All of them see each other there, and each deployment has to put its containers in it again.
- C. The proxy uses the network of the host. It is access to the host for a program that everybody on the Internet can reach.

**How the panel configures it**

- **1. A file, through the API of Docker.** The panel puts the configuration in the container, and runs `caddy reload` there. It works in the same way on every server, and Caddy says at once what is wrong.
- 2. The API of Caddy, over the network. It needs a port that is only for the panel, and another way to reach it on the other servers.

## Decision

Caddy, option A and option 1.

**The proxy**

- Each server has its own proxy. An administrator turns it on, in **Domains**, because it takes the ports 80 and 443 of the server. Nothing else has to be installed.
- It is the official image, `caddy`, fixed by its version and its digest. A new version of the panel brings the new one, and replaces the container.
- The container runs with a read-only file system, without capabilities except the one to use ports under 1024, and with `no-new-privileges`. It has no socket of Docker and no path of the host. Its volume has the certificates.
- For the rules of the panel it is a container with access to the host: only an administrator can change it, delete it, open a terminal in it, or use its volume. It has the private keys of every domain.
- The ports and the address can change, for a server that has something else there or that is behind another proxy.
- What the panel stores is the truth. The panel writes the whole configuration each time, and puts it back if somebody changed it.
- A change is applied before it is stored. If Caddy does not accept it, nothing changes.
- **The ports of the proxy are its own.** Only an administrator can publish another container on them, or stop the proxy. Otherwise an operator could put an application there and receive the visits of every domain. The ports where the panel had a domain stay reserved after the proxy is off.
- The network `opendeploy-proxy` is only for it, and nobody else enters there without access to the host.
- The errors that Caddy writes in its log leave out the headers of the request, because they can have a session. A viewer does not read that log.
- The panel only takes a container for its proxy when it has the label of the panel and the capability of the ports, which an operator cannot give. Another container or volume with the name `opendeploy-proxy` is never used, changed or deleted.
- A name that no domain has gets a `404`, and an application that is not there a `503`.

**The domains**

- A domain goes to a service of a stack or to a container, and to one of its ports. The port does not have to be published on the server.
- It can also only send to another domain, as `www.example.com` to `example.com`.
- One domain is one application on each server. Another one with the same name is refused.
- A service with several containers receives the requests in turns.
- The proxy enters and leaves the networks by itself, when a domain changes and when Docker says that a container did. Before a network is deleted, the proxy leaves it.
- A domain needs a network that is not the one of the host. An application with the network of the host already uses the ports of the server.
- The domains of a stack are deleted with it. The ones of a container that somebody deletes stay, and say that the application does not exist: it can come back with the same name.
- The proxy calls a container by its identifier when another network could have something else with the same name. When an application with access to the host ends, the proxy leaves its address at once.
- A name with letters as "ñ" is stored in its form of the network, with `xn--`. The interface turns one into the other.

**The certificates**

| Which | What it is |
|---|---|
| Automatic | From Let's Encrypt. The domain has to point to the server, and the ports 80 or 443 have to be open. Caddy renews it. |
| One of yours | A certificate and its key, which a person pastes. It is the only way for a domain with `*`. |
| Of the server | Caddy signs it. The browsers warn about it. It is for tests and private networks. |
| None | Only HTTP, as behind another proxy. |

- With a certificate, HTTP goes to HTTPS.
- The panel shows whether each certificate is there, when it ends, and what Let's Encrypt said if there is none.
- An administrator can use another authority that speaks ACME, with its own root certificate.
- Each domain has the certificate that it chose, also when somebody brought another one for all the names with `*`.
- **A certificate for a name of the panel, or for the one of an application with access to the host, is only for administrators.** Otherwise an operator could bring one that the proxy shows there.
- The keys that a person pastes are encrypted in the database, as the other credentials. The API never returns them.

**The panel with a domain**

- An administrator can give a domain to the panel itself, on its own server. The proxy speaks HTTPS with the panel inside of their network.
- The panel limits the failed logins of each address. The proxy says which one it is, and the panel only believes it with a secret that both have. Otherwise anybody could write another address in the request.
- **A name that was of the panel is only for administrators from then on**, also after its domain is deleted. The browsers keep the session of the panel for that name. An application of somebody else there could take it. A domain with `*` of an operator does not receive those names either: they answer `404`.
- The panel has one name, without `*`. Every other name under it would be of whoever writes it.
- The panel needs its own HTTPS for this. With it, the proxy knows that it speaks with the panel, and not with a container that took its address.

**Permissions**

| Permission | Administrator | Operator | Viewer |
|---|---|---|---|
| Turn the proxy on and off, and change its ports and its authority | Yes | No | No |
| Add, change and delete domains and certificates (`domains.manage`) | Yes | Yes | No |
| A name that the panel has, or had | Yes | No | No |
| A domain for a container or a stack with access to the host, or for the panel | Yes | No | No |
| See the domains and the state of their certificates | Yes | Yes | Yes |

An application can get access to the host after its domain was written. If who wrote it could not give that access, the proxy stops sending visits there until an administrator saves the domain again.

**What v0.6.0 does not have**

- Certificates with `*` from Let's Encrypt. They need the credentials of the DNS provider.
- Several applications in one domain, with a path for each one.
- A password in front of an application, limits of requests, and other rules of the proxy.

## Consequences

- No new dependency in the panel. The server runs one more container, of about 40 MB of memory.
- By asking for a certificate, the server accepts the [agreement of Let's Encrypt](https://letsencrypt.org/repository/). The names of the domains become public, in the logs of certificates. The form says it.
- Let's Encrypt limits how many certificates it gives to a domain each week.
- The proxy is in the network of each application with a domain. An application can reach the proxy there, and with it the other domains, as anybody on the Internet can.
- `docker compose down`, from outside of the panel, can find that the proxy is still in the network and leave it. The panel takes the proxy out some seconds later.
- Whoever deletes the volume of the proxy deletes the certificates. Caddy asks for them again.
