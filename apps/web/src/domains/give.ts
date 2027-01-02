import type { ServerScope } from '../servers/ServersProvider.tsx'
import { problemsOf, type DomainDraft, type DomainProblems } from './names.ts'

/**
 * Gets a server ready for a domain. It says what is wrong with what a person
 * wrote, or turns the proxy on when this is the first domain of the server.
 *
 * A form that creates an application does it before: when something else has the
 * ports 80 and 443, it creates nothing. id is the one of a domain that changes.
 */
export async function prepare(call: ServerScope['call'], draft: DomainDraft, port: string, id?: number): Promise<DomainProblems> {
  const [proxy, domains] = await Promise.all([call('proxyGet'), call('domainsList')])
  const problems = problemsOf(draft, port, { authority: proxy.authority, domains: domains.filter((other) => other.id !== id) })
  if (Object.keys(problems).length === 0 && !proxy.on) {
    await call('proxySet', { body: {} })
  }
  return problems
}
