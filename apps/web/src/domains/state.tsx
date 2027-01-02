import { useCallback, useState } from 'react'
import { useQuery, type Query } from '../api/query.ts'
import type { Domain, Proxy } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDate } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'

export interface DomainsOfServer {
  proxy: Proxy
  domains: readonly Domain[]
}

/** The domains of the server of the page. */
export function useDomains(): Query<DomainsOfServer> {
  const { call } = useServer()
  const [waits, setWaits] = useState(false)
  const query = useQuery(
    useCallback(async () => {
      const [proxy, domains] = await Promise.all([call('proxyGet'), call('domainsList')])
      setWaits(domains.some((domain) => domain.certificate.state === 'pending'))
      return { proxy, domains }
    }, [call]),
    // A certificate takes some seconds.
    { refreshMs: waits ? 2_000 : 15_000 },
  )
  useRefreshOn('container', query.reload)
  return query
}

/** How the HTTPS of a domain is when nothing is wrong with it. */
export function DomainFacts({ domain }: { domain: Domain }) {
  const { t, locale } = useI18n()
  const { tls, certificate } = domain
  const on =
    tls === 'none'
      ? t('domains.https.off')
      : certificate.state === 'valid' || certificate.state === 'unknown'
        ? // Only somebody can replace one that somebody brought.
          tls === 'own' && certificate.endsAt
          ? t('domains.https.until', { when: formatDate(locale, certificate.endsAt) })
          : t('domains.https.on')
        : ''
  return (
    <FactLine>
      {domain.port > 0 && t('domains.port', { port: domain.port })}
      {on}
    </FactLine>
  )
}

/** What needs attention in a domain. deploying says that its application is not there yet. */
export function DomainBadges({ domain, deploying = false }: { domain: Domain; deploying?: boolean }) {
  const { t } = useI18n()
  const { state } = domain.certificate
  return (
    <>
      {domain.problem !== '' && !deploying && (
        <Badge tone="warn" dot>
          {t('domains.problem')}
        </Badge>
      )}
      {state === 'pending' && (
        <Badge tone="info" dot="pulse">
          {t('domains.https.pending')}
        </Badge>
      )}
      {(state === 'failed' || state === 'expired' || state === 'unreadable') && (
        <Badge tone="danger" dot>
          {t(`domains.https.${state}`)}
        </Badge>
      )}
    </>
  )
}

/** Why something is wrong with a domain, and how to fix it. */
export function DomainHelp({ domain, deploying = false }: { domain: Domain; deploying?: boolean }) {
  const { t } = useI18n()
  const { state, refused, detail } = domain.certificate
  return (
    <>
      {domain.problem !== '' && !deploying && <p className="text-ink">{t(`domains.problems.${domain.problem}`)}</p>}
      {state === 'unreadable' && <p className="text-ink">{t('domains.https.unreadableHelp')}</p>}
      {state === 'failed' && (
        <>
          <p className="text-ink">
            {t(refused === '' || refused === 'other' ? 'domains.refusedOther' : `domains.refused.${refused}`)} {t('domains.https.again')}
          </p>
          {detail !== '' && <p className="font-mono text-xs break-words">{detail}</p>}
        </>
      )}
    </>
  )
}
