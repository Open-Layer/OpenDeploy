import { useCallback, useMemo, useState, type ReactNode } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import { groupsOf, type Contract, type Field, type Group, type Operation } from '../apidocs/contract.ts'
import { ChevronDownIcon, DownloadIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge, type Tone } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Code, Fact, Facts } from '../components/ui/Facts.tsx'
import { matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { download } from '../lib/download.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'

const tones: Record<string, Tone> = { GET: 'info', POST: 'ok', PUT: 'warn', PATCH: 'warn', DELETE: 'danger' }

function Fields({ title, fields, note }: { title: string; fields: readonly Field[]; note?: ReactNode }) {
  const { t } = useI18n()
  if (fields.length === 0 && !note) {
    return null
  }
  return (
    <section>
      <h4 className="text-[13px] font-medium text-ink">{title}</h4>
      {note && <p className="mt-1 text-[13px] text-muted">{note}</p>}
      {fields.length > 0 && (
        <ul className="mt-2 divide-y divide-line rounded-lg border border-line">
          {fields.map((field) => (
            <li key={field.name} className="grid gap-x-6 gap-y-1 px-3 py-2 sm:grid-cols-[minmax(0,2fr)_minmax(0,3fr)]">
              <div className="min-w-0">
                <span className="font-mono text-[13px] break-all text-ink">{field.name}</span>{' '}
                <span className="font-mono text-xs break-all text-faint">{field.type}</span>
                {field.required && <span className="ml-1.5 text-xs text-warn">{t('apiDocs.required')}</span>}
              </div>
              <div className="min-w-0 text-[13px] text-muted">
                {field.description && <p>{field.description}</p>}
                {field.values.length > 0 && <p className="font-mono text-xs break-words">{field.values.join(' | ')}</p>}
                {field.limits.length > 0 && <p className="font-mono text-xs break-all text-faint">{field.limits.join(' · ')}</p>}
              </div>
            </li>
          ))}
        </ul>
      )}
    </section>
  )
}

function OperationRow({ operation }: { operation: Operation }) {
  const { t, permission } = useI18n()
  const [open, setOpen] = useState(false)
  const { answer } = operation
  const needs =
    operation.permission === 'public'
      ? t('apiDocs.public')
      : operation.permission === 'authenticated'
        ? t('apiDocs.authenticated')
        : permission(operation.permission)
  const notes = { json: answer.type, empty: t('apiDocs.empty'), stream: t('apiDocs.stream'), socket: t('apiDocs.socket'), file: t('apiDocs.file') }
  return (
    <li>
      <details onToggle={(event) => setOpen(event.currentTarget.open)} className="group">
        <summary className="flex cursor-pointer list-none flex-wrap items-center gap-x-3 gap-y-1 px-5 py-3 hover:bg-raised [&::-webkit-details-marker]:hidden">
          <span className="w-16 shrink-0">
            <Badge tone={tones[operation.method] ?? 'neutral'}>{operation.method}</Badge>
          </span>
          <span className="min-w-0 font-mono text-[13px] break-all text-ink">{operation.path}</span>
          <span className="order-last min-w-0 basis-full text-[13px] text-muted sm:order-none sm:flex-1 sm:basis-60">{operation.summary}</span>
          <ChevronDownIcon className="ml-auto size-4 shrink-0 text-faint transition-transform group-open:rotate-180" />
        </summary>
        {/* The contract is long. An operation is only written when somebody opens it. */}
        {open && (
          <div className="flex flex-col gap-4 px-5 pt-1 pb-5">
            {operation.description && <p className="max-w-3xl text-sm text-muted">{operation.description}</p>}
            <Facts>
              <Fact label={t('apiDocs.permission')}>
                {needs} <Code>{`(${operation.permission})`}</Code>
              </Fact>
            </Facts>
            <Fields title={t('apiDocs.parameters')} fields={operation.parameters} />
            <Fields title={t('apiDocs.body')} fields={operation.body} />
            <Fields title={t('apiDocs.answer')} fields={answer.fields} note={notes[answer.kind]} />
          </div>
        )}
      </details>
    </li>
  )
}

function GroupCard({ group }: { group: Group }) {
  return (
    <section aria-label={group.name}>
      <h2 className="text-base font-semibold tracking-tight text-ink">{group.name}</h2>
      {group.description && <p className="mt-0.5 mb-3 text-[13px] text-muted">{group.description}</p>}
      <Card className="overflow-hidden">
        <ul className="divide-y divide-line">
          {group.operations.map((operation) => (
            <OperationRow key={operation.id} operation={operation} />
          ))}
        </ul>
      </Card>
    </section>
  )
}

/** The documentation of the API, from the contract that the panel serves. */
export function ApiPage() {
  const { t, locale } = useI18n()
  usePageTitle(t('apiDocs.title'))
  const query = useQuery(useCallback(() => call('metaContract'), []))
  const [search, setSearch] = useState('')
  const contract = query.data as Contract | undefined
  const groups = useMemo(() => (contract ? groupsOf(contract) : []), [contract])
  const shown = groups
    .map((group) => ({
      ...group,
      operations: group.operations.filter((operation) => matches(search, operation.path, operation.method, operation.summary, operation.permission, group.name)),
    }))
    .filter((group) => group.operations.length > 0)

  return (
    <>
      <PageHeader
        title={t('apiDocs.title')}
        subtitle={t('apiDocs.subtitle')}
        actions={
          contract && (
            <Button onClick={() => download('opendeploy-openapi.json', `${JSON.stringify(contract, undefined, 2)}\n`, 'application/json')}>
              <DownloadIcon className="size-[18px]" />
              {t('apiDocs.download')}
            </Button>
          )
        }
      />
      {query.error && !contract ? (
        <LoadError error={query.error} onRetry={query.reload} />
      ) : !contract ? (
        <CardSkeleton />
      ) : (
        <>
          <Card className="mb-6 p-5">
            <Facts>
              <Fact label={t('apiDocs.base')}>
                <Code>{`${location.origin}${contract.servers[0]?.url ?? ''}`}</Code>
              </Fact>
              <Fact label={t('apiDocs.version')}>{contract.info.version}</Fact>
              <Fact label={t('apiDocs.access')}>{t('apiDocs.accessBody')}</Fact>
              <Fact label={t('apiDocs.errors')}>{t('apiDocs.errorsBody')}</Fact>
              {locale !== 'en' && <Fact label={t('apiDocs.language')}>{t('apiDocs.languageBody')}</Fact>}
            </Facts>
          </Card>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('apiDocs.search')} />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches onClear={() => setSearch('')} />
          ) : (
            <div className="flex flex-col gap-7">
              {shown.map((group) => (
                <GroupCard key={group.name} group={group} />
              ))}
            </div>
          )}
        </>
      )}
    </>
  )
}
