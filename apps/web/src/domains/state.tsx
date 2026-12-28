import type { Domain, Proxy } from '../api/schema.ts'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDate } from '../lib/format.ts'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { addressOfDomain } from './names.ts'

/** The page of the domains of a server. */
export const domainsPath = '/domains'
export const certificatesPath = '/domains/certificates'

const tones: Record<Domain['certificate']['state'], Tone> = {
  none: 'neutral',
  valid: 'ok',
  expired: 'danger',
  pending: 'info',
  failed: 'danger',
  unreadable: 'danger',
  unknown: 'neutral',
}

/** Whether a domain waits for something that comes by itself. */
export function isWaiting(domain: Domain): boolean {
  return domain.certificate.state === 'pending'
}

/** How often to ask again. A certificate takes some seconds, and the rest changes by itself. */
export function refreshOf(domains: readonly Domain[] | undefined): number {
  return domains?.some(isWaiting) ? 2_000 : 15_000
}

/** The states of a domain. */
export function DomainBadges({ domain }: { domain: Domain }) {
  const { t } = useI18n()
  const { state } = domain.certificate
  return (
    <>
      {domain.problem !== '' && (
        <Badge tone="warn" dot>
          {t('domains.problem')}
        </Badge>
      )}
      <Badge tone={tones[state]} dot={state === 'pending' ? 'pulse' : state !== 'none'}>
        {t(`domains.certificate.${state}`)}
      </Badge>
      {domain.protected && <Badge>{t('domains.protected')}</Badge>}
    </>
  )
}

/** What is wrong with a domain, and how to fix it. */
export function DomainHelp({ domain }: { domain: Domain }) {
  const { t, locale } = useI18n()
  const { state, refused, detail, endsAt, issuer } = domain.certificate
  return (
    <>
      {domain.problem !== '' && <p className="text-warn">{t(`domains.problems.${domain.problem}`)}</p>}
      {state === 'valid' && endsAt && <p>{t('domains.certificate.until', { issuer, when: formatDate(locale, endsAt) })}</p>}
      {state === 'unreadable' && <p>{t('domains.certificate.unreadableBody')}</p>}
      {state === 'failed' && (
        <>
          <p className="text-danger">
            {t(refused === '' || refused === 'other' ? 'domains.refusedOther' : `domains.refused.${refused}`)} {t('domains.certificate.again')}
          </p>
          {detail !== '' && <p className="font-mono text-xs break-words">{detail}</p>}
        </>
      )}
    </>
  )
}

/** Where a domain goes, with a link to the application. */
export function DomainTarget({ domain }: { domain: Domain }) {
  const { t } = useI18n()
  const { to } = useServer()
  if (domain.kind === 'panel') {
    return <>{t('domains.panel')}</>
  }
  if (domain.kind === 'redirect') {
    return <>{t('domains.redirectTo', { name: domain.redirect })}</>
  }
  const path = domain.kind === 'service' ? `/stacks/${encodeURIComponent(domain.stack)}` : `/containers/${encodeURIComponent(domain.container)}`
  const name = domain.kind === 'container' ? domain.container : domain.stack === domain.service ? domain.stack : `${domain.stack} · ${domain.service}`
  return (
    <>
      <Link to={to(path)} className="rounded font-medium text-ink hover:text-accent">
        {name}
      </Link>
      {', '}
      {t('domains.port', { port: domain.port })}
    </>
  )
}

/** The name of a domain, which opens it. */
export function DomainName({ domain, proxy }: { domain: Domain; proxy: Proxy }) {
  const { t } = useI18n()
  const address = proxy.on ? addressOfDomain(domain, proxy) : undefined
  if (address === undefined) {
    return <span className="break-all">{domain.host}</span>
  }
  return (
    <a href={address} target="_blank" rel="noreferrer" title={t('domains.open', { name: domain.host })} className="rounded break-all hover:text-accent">
      {domain.host}
    </a>
  )
}
