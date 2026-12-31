import { useCallback, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { GitAccountChoice, Repository } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { matches, SearchField } from '../components/ui/Filters.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { repositoryPage, tokensPage } from './providers.ts'

const row = 'flex w-full items-center gap-3 px-4 py-2.5 text-left hover:bg-raised focus-visible:-outline-offset-2'

interface RepositoryListProps {
  /** A server where the person can deploy. The list is the same one on all of them. */
  server: number
  account: Pick<GitAccountChoice, 'id' | 'kind' | 'address'>
  /** Chooses one. Without it, each one leads to its page. */
  onChoose?: (path: string) => void
  /** The one that somebody chose, while the panel looks inside. */
  busy?: string
  /** The one that is chosen now. */
  current?: string
  /** Whether a person just opened it, to write in it at once. */
  autoFocus?: boolean
}

/** The repositories that an account reaches. */
export function RepositoryList({ server, account: { id: account, kind, address }, onChoose, busy, current, autoFocus }: RepositoryListProps) {
  const { t, locale, problem } = useI18n()
  const list = useQuery(useCallback(() => call('repositoriesList', { path: { server }, query: { account } }), [server, account]))
  const [search, setSearch] = useState('')
  const all: readonly Repository[] = list.data ?? []
  const shown = all.filter((repository) => matches(search, repository.path, repository.description))
  // An account can reach more than the ones that the server lists.
  const written = search.trim()
  const other = onChoose !== undefined && /^[^\s/]+(\/[^\s/]+)+$/.test(written) && !all.some((repository) => repository.path.toLowerCase() === written.toLowerCase())

  // GitHub does not say that a token leaves the private ones out, as a new one does.
  const tokens = tokensPage(kind, address)
  const missing = tokens !== undefined && (shown.length === 0 || !all.some((repository) => repository.private))

  if (list.loading) {
    return <p className="animate-pulse rounded-lg border border-line py-10 text-center text-sm text-muted">{t('git.fields.loading')}</p>
  }
  if (list.error && !list.data) {
    return (
      <div className="flex flex-col items-start gap-3">
        <FormError message={problem(list.error.code)} />
        <Button onClick={list.reload}>{t('common.retry')}</Button>
      </div>
    )
  }
  const contentOf = ({ path, description, private: hidden, archived, changedAt }: Repository) => (
    <>
      <span className="min-w-0 flex-1">
        <span className="flex min-w-0 items-center gap-2">
          <span className="truncate text-sm font-medium text-ink">{path}</span>
          {(hidden || archived) && (
            <span className="flex shrink-0 gap-1">
              {hidden && <Badge>{t('git.fields.private')}</Badge>}
              {archived && <Badge>{t('git.fields.archived')}</Badge>}
            </span>
          )}
        </span>
        {description !== '' && <span className="block truncate text-xs text-muted">{description}</span>}
      </span>
      <span className="shrink-0 text-xs text-muted">
        {busy === path ? t('git.fields.looking') : changedAt && <span className="max-sm:hidden">{formatDateTime(locale, changedAt)}</span>}
      </span>
    </>
  )
  return (
    <div className="flex flex-col gap-3">
      <div className="overflow-hidden rounded-lg border border-line">
        <div className="flex items-center border-b border-line">
          <SearchField inside autoFocus={autoFocus} value={search} onChange={setSearch} label={t('git.fields.search')} />
          {!onChoose && <p className="shrink-0 px-4 text-sm text-muted tabular-nums">{t('git.fields.count', { count: shown.length })}</p>}
        </div>
        {shown.length === 0 && !other ? (
          <p className="px-4 py-8 text-center text-sm text-muted">{t(all.length === 0 ? 'git.fields.none' : 'common.noMatches')}</p>
        ) : (
          <ul aria-label={t('git.fields.repositories')} className="max-h-80 divide-y divide-line overflow-y-auto">
            {other && (
              <li>
                <button
                  type="button"
                  disabled={busy !== undefined}
                  onClick={() => onChoose(written)}
                  className="w-full cursor-pointer px-4 py-3 text-left text-sm font-medium text-accent hover:bg-raised focus-visible:-outline-offset-2 disabled:cursor-default"
                >
                  {t('git.fields.useWritten', { path: written })}
                </button>
              </li>
            )}
            {shown.map((repository) => (
              <li key={repository.path}>
                {onChoose ? (
                  <button
                    type="button"
                    aria-current={repository.path === current || undefined}
                    disabled={busy !== undefined}
                    onClick={() => onChoose(repository.path)}
                    className={`${row} cursor-pointer disabled:cursor-default aria-[current]:bg-raised`}
                  >
                    {contentOf(repository)}
                  </button>
                ) : (
                  <a href={repositoryPage({ kind, address, path: repository.path })} target="_blank" rel="noreferrer" className={row}>
                    {contentOf(repository)}
                  </a>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
      {missing && (
        <p className="text-sm text-muted">
          {t('git.fields.missing')}{' '}
          <a href={tokens} target="_blank" rel="noreferrer" className="rounded font-medium text-accent hover:underline">
            {t('git.fields.tokens')}
          </a>
        </p>
      )}
    </div>
  )
}
