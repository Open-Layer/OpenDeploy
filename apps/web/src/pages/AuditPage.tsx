import { useCallback, useId, useMemo, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import { auditAreas, roles, type AuditEntry, type AuditPage as Part, type Operations } from '../api/schema.ts'
import { csvOf } from '../audit/csv.ts'
import { startOf } from '../audit/days.ts'
import { AuditIcon, DownloadIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { CheckField, SelectField, TextField } from '../components/ui/Field.tsx'
import { NoMatches } from '../components/ui/Filters.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { download } from '../lib/download.ts'
import { formatMoment } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { useAddressed } from '../router/router.tsx'
import { useServers } from '../servers/ServersProvider.tsx'

/** How many entries the page asks for each time. A file asks for the most that the panel gives. */
const pageSize = 50
const partSize = 200

/** The most entries of a file. More would keep the browser busy for too long. */
const fileSize = 20_000

interface Filter {
  user: string
  server: string
  area: string
  problems: boolean
  from: string
  to: string
}

const everything: Filter = { user: '', server: '0', area: '', problems: false, from: '', to: '' }

type Query = Operations['auditList']['query']

function queryOf({ user, server, area, problems, from, to }: Filter): Query {
  const [start, end] = [startOf(from), startOf(to, 1)]
  return { user, server: Number(server), area, problems, ...(start ? { from: start } : {}), ...(end ? { to: end } : {}) }
}

/** What the page shows. It stays in the address, except who: the address of a page is no place for an email. */
function useFilter(): [Filter, (part: Partial<Filter>) => void] {
  const [user, setUser] = useState(everything.user)
  const [server, setServer] = useAddressed('server', everything.server)
  const [area, setArea] = useAddressed<string>('area', everything.area, ['', ...auditAreas])
  const [problems, setProblems] = useAddressed<'yes' | ''>('problems', '', ['yes', ''])
  const [from, setFrom] = useAddressed('from', everything.from)
  const [to, setTo] = useAddressed('to', everything.to)
  const filter = useMemo(
    () => ({ user, server: /^\d+$/.test(server) ? server : everything.server, area, problems: problems === 'yes', from, to }),
    [user, server, area, problems, from, to],
  )
  const change = (part: Partial<Filter>) => {
    const next = { ...filter, ...part }
    setUser(next.user)
    setServer(next.server)
    setArea(next.area)
    setProblems(next.problems ? 'yes' : '')
    setFrom(next.from)
    setTo(next.to)
  }
  return [filter, change]
}

/** The name of the server of an entry: the one that it has now, or the one that it had. */
function useServerName(): (entry: AuditEntry) => string {
  const { list, nameOf } = useServers()
  return (entry) => {
    if (entry.server === 0) {
      return ''
    }
    const found = list.find(({ id }) => id === entry.server)
    return entry.serverName || (found ? nameOf(found) : `#${entry.server}`)
  }
}

function Row({ entry }: { entry: AuditEntry }) {
  const { t, locale, audit, reason } = useI18n()
  const { several } = useServers()
  const server = useServerName()(entry)
  const valueOf = (name: string, value: string): string => {
    if (value === 'true' || value === 'false') {
      return t(value === 'true' ? 'common.yes' : 'common.no')
    }
    if (name === 'scope' && (value === 'all' || value === 'sandboxes' || roles.some((role) => role === value))) {
      return t(`tokens.scopes.${value as 'viewer' | 'operator' | 'sandboxes' | 'all'}`)
    }
    if (name === 'days') {
      return value === '0' ? t('tokens.endless') : t('tokens.days', { count: Number(value) })
    }
    return value
  }
  const who = entry.user === '' ? t(entry.known ? 'audit.fromServer' : 'audit.nobody') : entry.user
  const why = entry.code === 'auth.forbidden' ? t('audit.forbidden') : entry.code === 'auth.code_required' ? t('audit.codeMissing') : reason(entry.code)
  const where = [several ? server : '', entry.remote].filter(Boolean)

  return (
    <li className="grid gap-x-5 gap-y-1.5 px-5 py-3 md:grid-cols-[minmax(0,1fr)_minmax(0,13rem)_8.5rem]">
      <div className="min-w-0">
        <p className="flex flex-wrap items-center gap-x-2 gap-y-1 text-sm font-medium text-ink">
          {audit('actions', entry.action)}
          {entry.outcome !== 'done' && <Badge tone={entry.outcome === 'failed' ? 'danger' : 'warn'}>{t(`audit.outcomes.${entry.outcome}`)}</Badge>}
          {entry.times > 1 && <Badge>{t('audit.times', { count: entry.times })}</Badge>}
        </p>
        {entry.facts.length > 0 && (
          <dl className="mt-1 flex flex-wrap gap-x-3 gap-y-0.5 text-sm">
            {entry.facts.map(({ name, value }) => (
              <div key={name} className="flex max-w-full gap-1.5">
                <dt className="shrink-0 text-muted">{audit('facts', name)}</dt>
                <dd className="min-w-0 break-words text-ink">{valueOf(name, value)}</dd>
              </div>
            ))}
          </dl>
        )}
        {entry.code !== '' && <p className="mt-1 text-sm text-muted">{why}</p>}
      </div>
      <div className="min-w-0 text-sm">
        <p className="flex flex-wrap items-center gap-x-1.5 text-ink">
          <span className="min-w-0 break-words">{who}</span>
          {!entry.known && entry.user !== '' && <span className="text-muted">({t('audit.unproven')})</span>}
        </p>
        {entry.token !== '' && <p className="break-words text-muted">{t('audit.withToken', { name: entry.token })}</p>}
        {where.length > 0 && <p className="break-words text-muted">{where.join(', ')}</p>}
      </div>
      <p className="text-sm text-muted md:text-right">
        <time dateTime={entry.at}>{formatMoment(locale, entry.at)}</time>
        {entry.times > 1 && (
          <span className="block text-xs">
            <time dateTime={entry.lastAt}>{t('audit.until', { when: formatMoment(locale, entry.lastAt) })}</time>
          </span>
        )}
      </p>
    </li>
  )
}

/** What people did in the panel, and what the panel refused. Nobody can change it here. */
export function AuditPage() {
  const { t, audit } = useI18n()
  const toast = useToast()
  const { list, several, nameOf } = useServers()
  const serverName = useServerName()
  usePageTitle(t('audit.title'))
  const listId = useId()
  const [filter, change] = useFilter()
  const first = useQuery(useCallback(() => call('auditList', { query: { ...queryOf(filter), limit: pageSize } }), [filter]))
  const people = useQuery(useCallback(() => call('auditPeople'), []))
  // What comes after the first part. Another filter, or loading again, starts from it.
  const [older, setOlder] = useState<{ after: Part; entries: readonly AuditEntry[]; next: number }>()
  const [busy, setBusy] = useState(false)

  const rest = older && older.after === first.data ? older : undefined
  const entries = [...(first.data?.entries ?? []), ...(rest?.entries ?? [])]
  const next = rest?.next ?? first.data?.next ?? 0
  const filtered = JSON.stringify(filter) !== JSON.stringify(everything)

  const more = async () => {
    const after = first.data
    if (!after) {
      return
    }
    setBusy(true)
    try {
      const part = await call('auditList', { query: { ...queryOf(filter), limit: pageSize, before: next } })
      setOlder({ after, entries: [...(rest?.entries ?? []), ...part.entries], next: part.next })
    } catch (error) {
      toast.failure(error)
    }
    setBusy(false)
  }

  const save = async () => {
    setBusy(true)
    try {
      const all: AuditEntry[] = []
      let before = 0
      do {
        const part = await call('auditList', { query: { ...queryOf(filter), limit: partSize, before } })
        all.push(...part.entries)
        before = part.next
      } while (before !== 0 && all.length < fileSize)
      // The mark at the start says to a spreadsheet that it is UTF-8.
      download(`opendeploy-audit-${new Date().toISOString().slice(0, 10)}.csv`, `\ufeff${csvOf(all, serverName)}`, 'text/csv;charset=utf-8')
      if (before !== 0) {
        toast.success(t('audit.partial', { count: all.length }))
      }
    } catch (error) {
      toast.failure(error)
    }
    setBusy(false)
  }

  return (
    <>
      <PageHeader
        title={t('audit.title')}
        subtitle={t('audit.subtitle')}
        actions={
          <Button onClick={save} disabled={busy || entries.length === 0}>
            <DownloadIcon className="size-[18px]" />
            {t('audit.download')}
          </Button>
        }
      />
      <Card className="mb-4 flex flex-col gap-4 p-5">
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-[repeat(auto-fit,minmax(10rem,1fr))]">
          <SelectField
            label={t('audit.who')}
            value={filter.user}
            onChange={(user) => change({ user })}
            options={[{ value: '', label: t('audit.everybody') }, ...(people.data?.users ?? []).map((name) => ({ value: name, label: name }))]}
          />
          <SelectField
            label={t('audit.area')}
            value={filter.area}
            onChange={(area) => change({ area })}
            options={[
              { value: '', label: t('common.all') },
              ...auditAreas.map((area) => ({ value: area as string, label: audit('areas', area) })).sort((a, b) => a.label.localeCompare(b.label)),
            ]}
          />
          {several && (
            <SelectField
              label={t('audit.server')}
              value={filter.server}
              onChange={(server) => change({ server })}
              options={[{ value: '0', label: t('common.all') }, ...list.map((server) => ({ value: String(server.id), label: nameOf(server) }))]}
            />
          )}
          <div className="grid grid-cols-2 gap-3 sm:contents">
            <TextField label={t('audit.from')} type="date" value={filter.from} max={filter.to || undefined} onChange={(event) => change({ from: event.target.value })} />
            <TextField label={t('audit.to')} type="date" value={filter.to} min={filter.from || undefined} onChange={(event) => change({ to: event.target.value })} />
          </div>
        </div>
        <CheckField label={t('audit.problems')} checked={filter.problems} onChange={(event) => change({ problems: event.target.checked })} />
      </Card>

      {first.loading && <CardSkeleton />}
      {first.error && !first.data && <LoadError error={first.error} onRetry={first.reload} />}
      {first.data && entries.length === 0 && (filtered ? <NoMatches onClear={() => change(everything)} /> : <Notice icon={<AuditIcon />} title={t('audit.empty')} />)}
      {entries.length > 0 && (
        <Card>
          <h2 id={listId} className="sr-only">
            {t('audit.title')}
          </h2>
          <ul aria-labelledby={listId} className="divide-y divide-line">
            {entries.map((entry) => (
              <Row key={entry.id} entry={entry} />
            ))}
          </ul>
        </Card>
      )}
      {next !== 0 && (
        <div className="mt-4 flex justify-center">
          <Button onClick={more} disabled={busy}>
            {t('audit.more')}
          </Button>
        </div>
      )}
    </>
  )
}
