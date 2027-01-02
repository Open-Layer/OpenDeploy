import type { ContainerSummary, Domain, DomainFields, Proxy, StackCheckService } from '../api/schema.ts'
import { readPort } from '../git/application.ts'

// What the forms of the domains find out by themselves: the name that a person
// wrote, the application that gets it, and the port of that application.

/** The container of the proxy. It has no domain of its own. */
const proxyContainer = 'opendeploy-proxy'

/**
 * Turns what a person wrote into the name of a domain. People paste the
 * address of a page, and write letters as "ñ", which a name has in another
 * form.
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

/** What a person writes about a domain. */
export interface DomainDraft {
  host: string
  /** Without one, it is the port that the application says. */
  port?: string
  /** Whether it has a certificate of Let's Encrypt. */
  secure: boolean
  /** The service of a stack that gets it, when the person chose one. */
  service?: string
}

export const noDomain: DomainDraft = { host: '', secure: false }

/** What is wrong with each field, as the codes of the API say it. */
export type DomainProblems = Partial<Record<'host' | 'port' | 'tls' | 'service', string>>

/**
 * Says what is wrong with a name. The server says it too, but a form that
 * creates an application needs to know before it exists.
 */
function problemOfHost(host: string): string | undefined {
  const name = isWild(host) ? host.slice(2) : host
  if (/^[\d.]+$/.test(name) || name.includes(':')) {
    return 'address'
  }
  const labels = name.split('.')
  const good = host.length <= 253 && labels.every((label) => /^[a-z\d]([a-z\d-]{0,61}[a-z\d])?$/.test(label)) && !/^\d+$/.test(labels.at(-1) ?? '') && (!isWild(host) || labels.length > 1)
  return good ? undefined : 'invalid_format'
}

/** Checks what a person wrote, with the port that the form shows. */
export function problemsOf({ host: text, secure }: DomainDraft, port: string, { authority, domains }: { authority: string; domains: readonly Pick<Domain, 'host'>[] }): DomainProblems {
  const host = hostFrom(text)
  const out: DomainProblems = {}
  const wrong = problemOfHost(host) ?? (domains.some((other) => other.host === host) ? 'taken' : undefined)
  if (wrong) {
    out.host = wrong
  } else if (secure && isWild(host)) {
    out.tls = 'wildcard'
  } else if (secure && authority === '' && !isPublic(host)) {
    out.tls = 'not_public'
  }
  if (readPort(port) === undefined) {
    out.port = 'invalid_port'
  }
  return out
}

/** An application that can have a domain. */
export type Target = { kind: 'service'; stack: string; service: string } | { kind: 'container'; container: string }

/** What a list of choices needs to tell the applications apart. */
export function keyOf(target: Target): string {
  return target.kind === 'service' ? `service/${target.stack}/${target.service}` : `container/${target.container}`
}

/** What the API needs to give a domain to an application. */
export function fieldsFor(target: Target, { host, secure }: DomainDraft, port: string): DomainFields {
  return { ...target, host: hostFrom(host), port: Number(port), tls: secure ? 'automatic' : 'none' }
}

/** A domain that the forms of the panel can change. The other ones only change with the API. */
export type PlainDomain = Domain & { kind: Target['kind']; tls: 'automatic' | 'none' }

export function isPlain(domain: Domain): domain is PlainDomain {
  return (domain.kind === 'service' || domain.kind === 'container') && (domain.tls === 'automatic' || domain.tls === 'none')
}

export function targetOf(domain: PlainDomain): Target {
  return domain.kind === 'service' ? { kind: 'service', stack: domain.stack, service: domain.service } : { kind: 'container', container: domain.container }
}

const inOrder = (a: string, b: string) => a.localeCompare(b, undefined, { numeric: true })

/** The applications of a server that can have a domain: the services of its stacks, and the other containers. */
export function targetsOf(containers: readonly ContainerSummary[]): Target[] {
  const services = new Map<string, Target>()
  const alone: string[] = []
  for (const container of containers) {
    if (container.self || container.name === proxyContainer) {
      continue
    }
    if (container.stack !== '' && container.service !== '') {
      const target: Target = { kind: 'service', stack: container.stack, service: container.service }
      services.set(keyOf(target), target)
    } else {
      alone.push(container.name)
    }
  }
  return [
    ...[...services].sort(([a], [b]) => inOrder(a, b)).map(([, target]) => target),
    ...alone.sort(inOrder).map((container): Target => ({ kind: 'container', container })),
  ]
}

/** The port where an application shows its pages when nothing says another one. */
export const usualPort = '80'

/** The ports that most applications show their pages at. */
const usual = [80, 8080, 3000, 8000, 5000]

/** The port that a domain most likely uses, of the ones that an application says. */
export function likelyPort(ports: readonly number[]): string {
  const rank = (port: number) => (usual.includes(port) ? usual.indexOf(port) : usual.length)
  const [best] = [...ports].sort((a, b) => rank(a) - rank(b))
  return best === undefined ? usualPort : String(best)
}

/**
 * The port of an application that runs. One that is on the server goes first,
 * because somebody already wanted to reach it.
 */
export function portOf(containers: readonly ContainerSummary[], target: Target): string {
  const ports = containers
    .filter((container) => (target.kind === 'service' ? container.stack === target.stack && container.service === target.service : container.name === target.container))
    .flatMap((container) => container.ports)
    .filter(({ protocol }) => protocol === 'tcp')
  const published = ports.filter(({ hostPort }) => hostPort !== 0)
  return likelyPort((published.length > 0 ? published : ports).map(({ containerPort }) => containerPort))
}

/**
 * The service of a file that gets a domain: the one that the person chose, or
 * the only one that can be. A database says no ports, most times.
 */
export function serviceFor(services: readonly Pick<StackCheckService, 'name' | 'ports'>[], chosen: string | undefined): Pick<StackCheckService, 'name' | 'ports'> | undefined {
  const open = services.filter(({ ports }) => ports.length > 0)
  const [only, ...others] = open.length > 0 ? open : services
  return services.find(({ name }) => name === chosen) ?? (others.length === 0 ? only : undefined)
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
