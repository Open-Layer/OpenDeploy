import type { ContainerSummary, Domain, Proxy } from '../api/schema.ts'

// What the pages of the domains find out by themselves: the name that a person
// wrote, the applications that can have one, and the port of each application.

/** The container of the proxy. It has no domain of its own. */
const proxyContainer = 'opendeploy-proxy'

/**
 * Turns what a person wrote into the name of a domain. People paste the
 * address of a page, and write letters as "ñ", which a name has in another
 * form. The server says what is wrong with the rest.
 */
export function hostFrom(text: string): string {
  const name = text
    .trim()
    .replace(/^https?:\/\//i, '')
    .replace(/[/?#].*$/, '')
    .replace(/\.$/, '')
    .toLowerCase()
  if (/^[\u0020-\u007e]*$/.test(name)) {
    return name
  }
  const [, wild = '', rest = ''] = /^(\*\.)?(.*)$/.exec(name) ?? []
  try {
    return wild + new URL(`http://${rest}`).hostname
  } catch {
    return name
  }
}

/** Whether a name is for every name under another one, as "*.example.com". */
export function isWild(host: string): boolean {
  return host.startsWith('*.')
}

/** Whether Let's Encrypt can sign a name. The server checks it too. */
export function isPublic(host: string): boolean {
  return host.includes('.') && !/\.(localhost|local|internal|lan|home|test|example|invalid|home\.arpa)$/.test(host)
}

/** Whether a certificate for a name is good for a domain. */
export function covers(name: string, host: string): boolean {
  if (name === host) {
    return true
  }
  // The * is only one part of the name.
  return isWild(name) && !isWild(host) && host.slice(host.indexOf('.')) === name.slice(1)
}

/** An application that a domain can go to. Its key is what a list of choices needs. */
export type Target = { kind: 'service'; stack: string; service: string } | { kind: 'container'; container: string } | { kind: 'panel' } | { kind: 'redirect' }

export function keyOf(target: Target): string {
  switch (target.kind) {
    case 'service':
      return `service/${target.stack}/${target.service}`
    case 'container':
      return `container/${target.container}`
    default:
      return target.kind
  }
}

export function targetOf(domain: Pick<Domain, 'kind' | 'stack' | 'service' | 'container'>): Target {
  switch (domain.kind) {
    case 'service':
      return { kind: 'service', stack: domain.stack, service: domain.service }
    case 'container':
      return { kind: 'container', container: domain.container }
    default:
      return { kind: domain.kind }
  }
}

const inOrder = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true })

/** The applications of a server that can have a domain. The panel has its own choice. */
export function targetsOf(containers: readonly ContainerSummary[]): { services: Target[]; containers: Target[] } {
  const services = new Map<string, Target>()
  const alone: string[] = []
  for (const container of containers) {
    if (container.self || container.name === proxyContainer) {
      continue
    }
    if (container.project !== '' && container.service !== '') {
      const target: Target = { kind: 'service', stack: container.project, service: container.service }
      services.set(keyOf(target), target)
    } else {
      alone.push(container.name)
    }
  }
  return {
    services: [...services].sort(([a], [b]) => inOrder(a, b)).map(([, target]) => target),
    containers: alone.sort(inOrder).map((container) => ({ kind: 'container', container })),
  }
}

/** The ports that most applications show their pages at. */
const usual = [80, 8080, 3000, 8000, 5000]

/**
 * The ports of an application that a domain can use, from the most likely one.
 * One that is on the server goes first, because somebody already wanted to
 * reach it. A container that does not run says none.
 */
export function portsOf(containers: readonly ContainerSummary[], target: Target): number[] {
  const members = containers.filter((container) =>
    target.kind === 'service'
      ? container.project === target.stack && container.service === target.service
      : target.kind === 'container' && container.name === target.container,
  )
  const published = new Map<number, boolean>()
  for (const { containerPort, hostPort, protocol } of members.flatMap((container) => container.ports)) {
    if (protocol === 'tcp') {
      published.set(containerPort, published.get(containerPort) === true || hostPort !== 0)
    }
  }
  const rank = (port: number) => {
    const place = usual.indexOf(port)
    return (published.get(port) ? 0 : 100) + (place < 0 ? usual.length : place)
  }
  return [...published.keys()].sort((a, b) => rank(a) - rank(b) || a - b)
}

/** The address of the page of a domain, or nothing for one with a "*". */
export function addressOfDomain(domain: Pick<Domain, 'host' | 'tls'>, proxy: Pick<Proxy, 'httpPort' | 'httpsPort'>): string | undefined {
  if (isWild(domain.host)) {
    return undefined
  }
  const plain = domain.tls === 'none'
  const port = plain ? proxy.httpPort : proxy.httpsPort
  return `${plain ? 'http' : 'https'}://${domain.host}${port === (plain ? 80 : 443) ? '' : `:${port}`}`
}
