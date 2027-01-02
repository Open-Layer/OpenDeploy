# 0039 — Domains in the interface again

- Status: Accepted
- Date: 2027-01-01
- Approval: On 2027-01-01 the maintainer asked for several websites on one server, each one with its name and without publishing its port, and with Let's Encrypt only where somebody turns it on. The maintainer chose to have it in OpenDeploy, said what was wrong with the interface of v1.2.0, and approved the plan of this design. The details that only appeared while building it follow that plan.

## Context

[ADR 0035](0035-without-domains-and-catalog.md) took the domains out of the interface until they had another design, and kept the proxy of [ADR 0013](0013-domains-and-certificates.md) in the API.

The maintainer said what was wrong with the first one: too many steps, too many choices and texts, and nothing about domains while creating an application.

## Options

- **A. Another interface over the same proxy.** The engine works and has its tests. Only what people see changes.
- B. A proxy that people install from a container, as Nginx Proxy Manager. The panel would not know which application has which name, and nobody would check it.
- C. Bring back the interface of v1.2.0. It is the one that did not work.

## Decision

A.

**What a person answers**

- The domain of an application is three things: its name, the port inside of the container, and whether it has HTTPS with Let's Encrypt. They are the same fields in every form.
- They are in the forms that create a container, a stack or a deployment of code. An application also has a card with its domains, and **Domains** in the menu has all of them.
- HTTPS is off until somebody turns it on, and one line says what that means. Turning it on or off later is one action in the menu of the domain.
- The panel suggests the port: the one that the form opens, the one that the image or the file says, or 80.
- A stack with several services asks which one gets the domain, unless only one of them has ports.
- Code that the panel builds, with a domain, opens no port on the server.

**The proxy**

- There is no step to turn it on. The first domain of a server does it, and the form says before that it uses the ports 80 and 443. It still needs an administrator: an operator reads who can add the first one.
- The form does it, and looks whether the name is free, before it creates the application. When something else has those ports, it says so and creates nothing.
- If the domain fails after that, the application stays, and the person adds the domain in its page.
- **Domains** shows the proxy only when it has a problem. Turning it off is in the menu of the page.

**What only the API has**

Certificates of somebody, the ones that the proxy signs, another authority, other ports, a domain that sends to another one, and the domain of the panel. Who already has one of them sees it in the list and can delete it, and changes it with the API.

**What changes in the API**

- The operations of the domains are not `deprecated` anymore. The ones of the templates still are.
- A stack can have a domain before it has containers, because it gets them after somebody creates it. The proxy finds them when they start. Who cannot give access to the server still cannot give a name to an application that has it: the proxy looks at it then.
- A container that changes its name keeps its domains. Before, they stayed with the old name.
- `stacks.check` says the TCP ports of each service.

**What does not change**

- The catalog stays only in the API.
- The agents have no tools for domains, and the website does not offer them. The maintainer did not ask for it. [ADR 0040](0040-more-tools-for-the-agents.md) gave them to the agents.

## Consequences

- The ports 80 and 443 of a server are of its proxy after its first domain.
- Without HTTPS, what people write in a page travels without encryption. Whoever wants it only has to mark one box, after its DNS points to the server.
- The panel cannot know whether the DNS of a name without HTTPS points to the server. With HTTPS, Let's Encrypt says it.
- A certificate from the real Let's Encrypt was not tested: the tests use Pebble, its test server.

## Supersedes / Superseded by

Changes what [ADR 0035](0035-without-domains-and-catalog.md) says about the domains, and completes [ADR 0013](0013-domains-and-certificates.md).
