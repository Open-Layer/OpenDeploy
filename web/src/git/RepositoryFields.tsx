import { useCallback, useEffect, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { GitAccountChoice, Repository, RepositoryLook } from '../api/schema.ts'
import { GitIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { matches, SearchField } from '../components/ui/Filters.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { formatDateTime } from '../lib/format.ts'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'
import { foldersOf } from './application.ts'
import { gitPath } from './controls.tsx'
import { serverName, short } from './providers.ts'

/** Where the code of a stack is. */
export interface Choice {
  account: number
  path: string
  branch: string
  folder: string
}

/** A choice, and what the panel found there. */
export interface Found extends Choice {
  look: RepositoryLook
}

/** The account of the public repositories, which need none. */
const noAccount = 0

/** The repositories of an account, to choose one. */
function RepositoryList({ account, busy, onChoose }: { account: number; busy: string | undefined; onChoose: (path: string) => void }) {
  const { t, locale, problem } = useI18n()
  const { call } = useServer()
  const list = useQuery(useCallback(() => call('repositoriesList', { query: { account } }), [call, account]))
  const [search, setSearch] = useState('')
  const all: readonly Repository[] = list.data ?? []
  const shown = all.filter((repository) => matches(search, repository.path, repository.description))
  // An account can reach more than the ones that the server lists.
  const written = search.trim()
  const other = /^[^\s/]+(\/[^\s/]+)+$/.test(written) && !all.some((repository) => repository.path.toLowerCase() === written.toLowerCase())

  if (list.loading) {
    return <p className="animate-pulse py-6 text-center text-sm text-muted">{t('git.fields.loading')}</p>
  }
  if (list.error && !list.data) {
    return (
      <div className="flex flex-col items-start gap-3">
        <FormError message={problem(list.error.code)} />
        <Button onClick={list.reload}>{t('common.retry')}</Button>
      </div>
    )
  }
  return (
    <div className="flex flex-col gap-3">
      <div className="flex">
        <SearchField value={search} onChange={setSearch} label={t('git.fields.search')} />
      </div>
      {shown.length === 0 && !other ? (
        <p className="py-6 text-center text-sm text-muted">{t(all.length === 0 ? 'git.fields.none' : 'common.noMatches')}</p>
      ) : (
        <ul aria-label={t('git.fields.repositories')} className="max-h-80 divide-y divide-line overflow-y-auto rounded-lg border border-line">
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
              <button
                type="button"
                disabled={busy !== undefined}
                onClick={() => onChoose(repository.path)}
                className="flex w-full cursor-pointer items-center gap-3 px-4 py-2.5 text-left hover:bg-raised focus-visible:-outline-offset-2 disabled:cursor-default"
              >
                <span className="min-w-0 flex-1">
                  <span className="flex min-w-0 items-center gap-2">
                    <span className="truncate text-sm font-medium text-ink">{repository.path}</span>
                    {repository.private && <Badge>{t('git.fields.private')}</Badge>}
                  </span>
                  {repository.description !== '' && <span className="block truncate text-xs text-muted">{repository.description}</span>}
                </span>
                <span className="shrink-0 text-xs text-muted">
                  {busy === repository.path ? t('git.fields.looking') : repository.changedAt && <span className="max-sm:hidden">{formatDateTime(locale, repository.changedAt)}</span>}
                </span>
              </button>
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}

interface RepositoryFieldsProps {
  /** What the stack has now, to change a part of it. */
  initial?: Choice
  found: Found | undefined
  onFind: (found: Found | undefined) => void
}

/**
 * The account, the repository, the branch and the folder of an application.
 * The panel looks inside each time that one of them changes.
 */
export function RepositoryFields({ initial, found, onFind }: RepositoryFieldsProps) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const { call } = useServer()
  const session = useSession()
  const accounts = useQuery(useCallback(() => call('repositoriesAccounts'), [call]))
  const [chosen, setChosen] = useState<number | undefined>(initial?.account)
  const [address, setAddress] = useState('')
  const [branches, setBranches] = useState<readonly string[]>([])
  const [busy, setBusy] = useState<string>()
  const [errors, setErrors] = useState(noErrors)
  // Only the answer of the last question counts.
  const question = useRef(0)

  const list: readonly GitAccountChoice[] = accounts.data ?? []
  const account = chosen !== undefined && (chosen === noAccount || list.some(({ id }) => id === chosen)) ? chosen : (list[0]?.id ?? noAccount)

  const look = async (choice: Choice) => {
    const own = ++question.current
    setBusy(choice.path)
    setErrors(noErrors)
    try {
      const { account, path, branch, folder } = choice
      const seen = await call('repositoriesInspect', { body: { account, repository: path, branch, folder } })
      if (own !== question.current) {
        return
      }
      onFind({ account, path: account === noAccount ? path : seen.repository, branch: seen.branch, folder, look: seen })
      if (found?.path !== choice.path || branches.length === 0) {
        setBranches([])
        // The person can go on without the other branches.
        const others = await call('repositoriesBranches', { query: { account, repository: path } }).catch(() => [])
        if (own === question.current) {
          setBranches(others)
        }
      }
    } catch (error) {
      if (own === question.current) {
        setErrors(formErrors(error, ['repository', 'branch', 'folder'], i18n))
      }
    }
    if (own === question.current) {
      setBusy(undefined)
    }
  }

  // A stack that has a repository starts with it.
  const first = useRef(initial)
  const lookFirst = useRef(look)
  useEffect(() => {
    const { current } = first
    first.current = undefined
    if (current) {
      void lookFirst.current(current)
    }
  }, [])

  if (accounts.loading) {
    return <p className="animate-pulse py-6 text-center text-sm text-muted">{t('common.loading')}</p>
  }

  if (found) {
    const { commit, folders } = found.look
    const options = [...new Set([found.branch, ...branches])]
    const places = foldersOf(found.folder, folders)
    return (
      <div className="flex flex-col gap-5">
        <div className="flex items-center gap-3 rounded-lg border border-line px-4 py-3">
          <GitIcon className="size-5 shrink-0 text-faint" />
          <div className="min-w-0 flex-1">
            <p className="truncate text-sm font-medium text-ink">{found.look.repository}</p>
            <p className="truncate text-xs text-muted">{serverName(found.look)}</p>
          </div>
          <Button
            size="sm"
            onClick={() => {
              question.current++
              setBusy(undefined)
              setErrors(noErrors)
              setBranches([])
              onFind(undefined)
            }}
          >
            {t('git.fields.change')}
          </Button>
        </div>
        <FormError message={errors.form ?? errors.fields.repository} detail={errors.detail} />
        <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
          <SelectField
            label={t('git.fields.branch')}
            value={found.branch}
            onChange={(branch) => void look({ ...found, branch })}
            options={options.map((branch) => ({ value: branch, label: branch }))}
            error={errors.fields.branch}
            disabled={busy !== undefined}
          />
          {places.length > 1 && (
            <SelectField
              label={t('git.fields.folder')}
              value={found.folder}
              onChange={(folder) => void look({ ...found, folder })}
              options={places.map((folder) => ({ value: folder, label: folder === '' ? t('git.fields.mainFolder') : folder }))}
              error={errors.fields.folder}
              disabled={busy !== undefined}
            />
          )}
        </div>
        <p role="status" className="text-[13px] break-words text-muted">
          {busy !== undefined ? (
            <span className="animate-pulse">{t('git.fields.looking')}</span>
          ) : (
            <>
              <span className="font-mono text-xs text-ink">{short(commit.hash)}</span> {commit.message}
              {commit.at && <span className="text-faint"> · {formatDateTime(locale, commit.at)}</span>}
            </>
          )}
        </p>
      </div>
    )
  }

  const enter = () => {
    if (address.trim() === '') {
      setErrors({ form: undefined, fields: { repository: i18n.fieldProblem('repository', 'required') } })
      return
    }
    void look({ account: noAccount, path: address.trim(), branch: '', folder: '' })
  }
  return (
    <div className="flex flex-col gap-5">
      {list.length > 0 && (
        <SelectField
          label={t('git.fields.account')}
          value={String(account)}
          onChange={(value) => {
            question.current++
            setBusy(undefined)
            setErrors(noErrors)
            setChosen(Number(value))
          }}
          options={[...list.map(({ id, name }) => ({ value: String(id), label: name })), { value: String(noAccount), label: t('git.fields.public') }]}
        />
      )}
      {account === noAccount ? (
        <>
          <FormError message={errors.form} detail={errors.detail} />
          <div className="flex flex-col gap-3">
            <TextField
              label={t('git.fields.address')}
              name="repository"
              value={address}
              onChange={(event) => setAddress(event.target.value)}
              onKeyDown={(event: KeyboardEvent) => {
                if (event.key === 'Enter') {
                  // The form around this one is for later.
                  event.preventDefault()
                  enter()
                }
              }}
              error={errors.fields.repository}
              help={t('git.fields.addressHelp')}
              placeholder="https://github.com/owner/repository"
              inputMode="url"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
            <div>
              <Button variant="primary" onClick={enter} disabled={busy !== undefined}>
                {t(busy === undefined ? 'git.fields.look' : 'git.fields.looking')}
              </Button>
            </div>
          </div>
          {list.length === 0 && (
            <p className="text-[13px] text-muted">
              {session.can('git.manage') ? (
                <>
                  {t('git.fields.noAccounts')}{' '}
                  <Link to={gitPath} className="rounded font-medium text-accent hover:underline">
                    {t('git.fields.addAccount')}
                  </Link>
                </>
              ) : (
                t('git.fields.askAccount')
              )}
            </p>
          )}
        </>
      ) : (
        <>
          <FormError message={errors.form ?? errors.fields.repository} detail={errors.detail} />
          <RepositoryList key={account} account={account} busy={busy} onChoose={(path) => void look({ account, path, branch: '', folder: '' })} />
        </>
      )}
    </div>
  )
}
