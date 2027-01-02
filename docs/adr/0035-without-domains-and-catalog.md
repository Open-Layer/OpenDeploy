# 0035 — The interface without domains and catalog

- Status: Accepted
- Date: 2026-12-29
- Approval: On 2026-12-29 the maintainer asked to remove Domains and Catalog, because they do not work as wanted. They can come back later, with another design. The details below were decided to do it, and the maintainer approved them directly on 2026-12-30, without a decision issue.
- Changed on 2027-01-01 by [ADR 0039](0039-domains-again.md): the domains are in the interface again. The catalog is not.

## Context

The [catalog](0010-application-catalog.md) came with v0.3.0, and the [domains](0013-domains-and-certificates.md) with v0.6.0. Each one has a section in the interface, a part in the API and tools for the agents.

Some of it cannot simply disappear:

- A program for v1.0.0 works with every version 1.x ([ADR 0018](0018-first-stable-version.md)), and their operations are part of v1.0.0.
- A server can have the proxy with domains that people visit today. An update of the panel cannot turn them off.

## Options

- **A. Remove them from what people and agents see, and keep the API.** What works goes on, and the promise too. The code stays, with its tests.
- B. Remove the code and the operations. It breaks the promise, so it needs a version 2.0.0, and the domains of the servers would stop or stay without anybody who renews their settings.
- C. Hide them behind a setting. Two parts that do not work as wanted would go on in the interface, and somebody has to look after them.

## Decision

A.

- The interface has no **Catalog** and no **Domains**, and no card of domains in a stack or in a container. The table of roles does not show their permissions.
- The agents have no tools for templates or for domains.
- The operations with the tags `Templates` and `Domains` are `deprecated` in the contract. They do the same as before. The page **API** of the panel does not list them.
- Their two guides are gone. [The guide of the API](../api.md#what-only-the-api-has) says how to see the domains of a server and how to turn its proxy off.
- What was installed from the catalog is a stack, and nothing changes in it. The templates that somebody wrote stay in the database.
- The installer does not look at the ports 80 and 443 anymore.
- The website does not offer them.

## Consequences

- To bring one of them back, its interface is in v1.2.0. The new design decides what is used again.
- The code of the proxy and of the templates needs its fixes of security while the API has it. `make templates` is still part of a version.
- Without domains, an application answers at a port of the server. HTTPS needs a proxy of the person, or another service in front.

## Supersedes / Superseded by

Changes [ADR 0010](0010-application-catalog.md) and [ADR 0013](0013-domains-and-certificates.md), and the tools of [ADR 0023](0023-agents.md). [ADR 0039](0039-domains-again.md) changes what it says about the domains.
