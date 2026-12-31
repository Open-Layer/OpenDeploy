import { useCallback, useEffect, useId, useRef, useState, type KeyboardEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { GitAccountChoice, RepositoryLook, StackRepositoryChoice, UploadedCode } from '../api/schema.ts'
import { ChevronDownIcon, FileIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { control, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { LinesSkeleton } from '../components/ui/Notice.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { Link } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'
import { foldersOf, repositoryName } from './application.ts'
import { gitPath } from './controls.tsx'
import { kindNames, repositoryPage, serverName, short, uploadName, type GitKind } from './providers.ts'
import { RepositoryList } from './RepositoryList.tsx'
import { UploadField } from './UploadField.tsx'

/** Where the code of a stack is in Git. */
export interface Choice {
  account: number
  path: string
  branch: string
  folder: string
}

/** What the panel found where the code is. */
export type Found = { folder: string } & ((Choice & { look: RepositoryLook; upload?: undefined }) | { look: UploadedCode; upload: string })

/** The account of the public repositories, which need none. */
const noAccount = 0

/** Where the code can be: the repositories of an account, a public one, or a file. */
type Source = GitKind | 'public' | 'file'
const sources: readonly Source[] = ['github', 'gitlab', 'gitea', 'public', 'file']

/** What the API needs to find the code again. */
export function sourceOf(found: Found): Omit<StackRepositoryChoice, 'file' | 'builder'> {
  const { folder } = found
  if (found.upload !== undefined) {
    return { code: found.look.hash, message: found.upload.slice(0, 200), folder }
  }
  const { account, path, branch } = found
  return { account, path, branch, folder }
}

/** What tells apart two places of code. Another branch of a repository is the same one. */
export function placeOf(found: Found | undefined): string | undefined {
  return found?.upload ?? found?.path
}

/** How the application is called where its code is. */
export function nameOf(found: Found): string {
  return found.upload === undefined ? repositoryName(found.look.repository) : uploadName(found.upload)
}

/** The places where the code can be, next to each other. */
function Sources({ value, onChange }: { value: Source; onChange: (value: Source) => void }) {
  const { t } = useI18n()
  const name = useId()
  return (
    <fieldset className="min-w-0">
      <legend className="sr-only">{t('git.fields.where')}</legend>
      <div className="flex gap-4 overflow-x-auto border-b border-line sm:gap-6">
        {sources.map((source) => (
          <label
            key={source}
            className="relative shrink-0 cursor-pointer rounded-t border-b-2 border-transparent py-2.5 text-sm font-medium whitespace-nowrap text-muted transition-colors hover:text-ink has-checked:border-accent has-checked:text-ink has-focus-visible:outline-2 has-focus-visible:-outline-offset-2 has-focus-visible:outline-accent"
          >
            <input type="radio" name={name} className="absolute inset-0 size-full cursor-pointer opacity-0" checked={source === value} onChange={() => onChange(source)} />
            {source === 'public' || source === 'file' ? t(`git.fields.${source}`) : kindNames[source]}
          </label>
        ))}
      </div>
    </fieldset>
  )
}

interface RepositoryFieldsProps {
  /** What the stack has now, to change a part of it. Of code that somebody uploaded, only its folder. */
  initial?: Choice | { folder: string }
  found: Found | undefined
  onFind: (found: Found | undefined) => void
}

/**
 * The place, the repository, the branch and the folder of an application.
 * The panel looks inside each time that one of them changes.
 */
export function RepositoryFields({ initial, found, onFind }: RepositoryFieldsProps) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const { call, id: server } = useServer()
  const session = useSession()
  const accounts = useQuery(useCallback(() => call('repositoriesAccounts'), [call]))
  const start = initial && 'account' in initial ? initial : undefined
  const [chosen, setChosen] = useState<Source | undefined>(initial && !start ? 'file' : undefined)
  const [account, setAccount] = useState(start?.account)
  const [address, setAddress] = useState(start?.account === noAccount ? start.path : '')
  const [branches, setBranches] = useState<readonly string[]>([])
  /** Whether the list is open over a repository that is already chosen. */
  const [picking, setPicking] = useState(false)
  const [busy, setBusy] = useState<string>()
  const [errors, setErrors] = useState(noErrors)
  /** A stack that has a repository starts with it: until then, there is nothing to choose. */
  const [starting, setStarting] = useState(start !== undefined)
  const picker = useRef<HTMLButtonElement>(null)
  const label = useId()
  // Only the answer of the last question counts.
  const question = useRef(0)

  const list: readonly GitAccountChoice[] = accounts.data ?? []
  const first = start ? list.find(({ id }) => id === start.account) : list[0]
  const source = chosen ?? first?.kind ?? 'public'
  const own = list.filter(({ kind }) => kind === source)
  const place = own.find(({ id }) => id === account) ?? own[0]

  /** Forgets what the panel was looking at, because the person goes to another place. */
  const forget = () => {
    question.current++
    setBusy(undefined)
    setErrors(noErrors)
    setBranches([])
    setPicking(false)
    if (found) {
      onFind(undefined)
    }
  }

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
      setPicking(false)
      if (placeOf(found) !== choice.path || branches.length === 0) {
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

  /** Looks at another folder of the code that somebody uploaded. */
  const lookUpload = async (code: UploadedCode, upload: string, folder: string) => {
    const own = ++question.current
    setBusy(upload)
    setErrors(noErrors)
    try {
      const seen = folder === '' && code.folders.length > 0 && found === undefined ? code : await call('codeGet', { path: { hash: code.hash }, query: { folder } })
      if (own === question.current) {
        onFind({ folder, look: seen, upload })
      }
    } catch (error) {
      if (own === question.current) {
        setErrors(formErrors(error, ['folder'], i18n))
      }
    }
    if (own === question.current) {
      setBusy(undefined)
    }
  }
  const uploaded = (code: UploadedCode, name: string) => {
    // The new version of an application is usually in the same folder.
    const folder = initial?.folder ?? ''
    void lookUpload(code, name, code.paths.some((path) => path.startsWith(`${folder}/`)) ? folder : '')
  }

  const toStart = useRef(start)
  const lookFirst = useRef(look)
  useEffect(() => {
    const { current } = toStart
    toStart.current = undefined
    if (current) {
      void lookFirst.current(current).finally(() => setStarting(false))
    }
  }, [])

  // The list where the focus was goes away when the person chooses.
  const chose = useRef(false)
  const open = place !== undefined && (!found || picking)
  useEffect(() => {
    if (chose.current && !open) {
      chose.current = false
      picker.current?.focus()
    }
  }, [open])

  if (accounts.loading || (starting && !found)) {
    return <LinesSkeleton />
  }

  const enter = () => {
    if (address.trim() === '') {
      setErrors({ form: undefined, fields: { repository: i18n.fieldProblem('repository', 'required') } })
      return
    }
    void look({ account: noAccount, path: address.trim(), branch: '', folder: '' })
  }
  const inGit = found?.upload === undefined ? found : undefined
  const places = found ? foldersOf(found.folder, found.look.folders) : []
  return (
    <div className="flex flex-col gap-5">
      <Sources
        value={source}
        onChange={(next) => {
          forget()
          setChosen(next)
        }}
      />
      <FormError message={errors.form ?? (place ? errors.fields.repository : undefined)} detail={errors.detail} />
      {source === 'file' ? (
        found?.upload === undefined ? (
          <UploadField onUpload={uploaded} />
        ) : (
          <div className="flex items-center gap-3">
            <FileIcon className="size-5 shrink-0 text-faint" />
            <div className="min-w-0 flex-1">
              <p className="truncate text-sm font-medium text-ink">{found.upload}</p>
              <p className="truncate text-xs text-muted">{t('git.upload.content', { count: found.look.files, size: formatBytes(locale, found.look.size) })}</p>
            </div>
            <Button size="sm" onClick={forget}>
              {t('git.fields.change')}
            </Button>
          </div>
        )
      ) : source === 'public' ? (
        <TextField
          label={t('git.fields.address')}
          name="repository"
          value={address}
          onChange={(event) => {
            setAddress(event.target.value)
            forget()
          }}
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
          action={
            <Button variant={found ? 'secondary' : 'primary'} className="h-10" onClick={enter} disabled={busy !== undefined}>
              {t(busy !== undefined && !found ? 'git.fields.looking' : 'git.fields.look')}
            </Button>
          }
        />
      ) : place ? (
        <>
          {own.length > 1 && (
            <SelectField
              label={t('git.fields.account')}
              value={String(place.id)}
              onChange={(next) => {
                forget()
                setAccount(Number(next))
              }}
              options={own.map(({ id, name }) => ({ value: String(id), label: name }))}
            />
          )}
          <div
            className="flex flex-col gap-1.5"
            onKeyDown={(event) => {
              if (event.key === 'Escape' && found && picking) {
                // Only the list closes, and not the dialog around it.
                event.preventDefault()
                event.stopPropagation()
                chose.current = true
                setPicking(false)
              }
            }}
          >
            <div className="flex items-baseline justify-between gap-3 text-sm">
              <span id={label} className="font-medium text-ink">
                {t('git.fields.repository')}
              </span>
              {inGit && (
                <a href={repositoryPage({ ...inGit.look, path: inGit.look.repository })} target="_blank" rel="noreferrer" className="rounded text-muted hover:text-ink hover:underline">
                  {t('git.fields.see', { name: serverName(inGit.look) })}
                </a>
              )}
            </div>
            {inGit && (
              <button
                ref={picker}
                type="button"
                aria-labelledby={`${label} ${label}-value`}
                aria-expanded={picking}
                onClick={() => setPicking(!picking)}
                className={cx(control, 'flex cursor-pointer items-center gap-3 border-line-strong text-left')}
              >
                <span id={`${label}-value`} className="min-w-0 flex-1 truncate">
                  {inGit.look.repository}
                </span>
                <ChevronDownIcon className={cx('size-4 shrink-0 text-faint transition-transform', picking && 'rotate-180')} />
              </button>
            )}
            {open && (
              <RepositoryList
                key={place.id}
                server={server}
                account={place}
                busy={busy}
                current={inGit?.look.repository}
                autoFocus={picking}
                onChoose={(path) => {
                  chose.current = true
                  void look({ account: place.id, path, branch: '', folder: '' })
                }}
              />
            )}
          </div>
        </>
      ) : (
        <p className="text-sm text-muted">
          {session.can('git.manage') ? (
            <>
              {t('git.fields.noAccount', { name: kindNames[source] })}{' '}
              <Link to={gitPath} className="rounded font-medium text-accent hover:underline">
                {t('git.fields.addAccount')}
              </Link>
            </>
          ) : (
            t('git.fields.askAccount', { name: kindNames[source] })
          )}
        </p>
      )}
      {found && (
        <>
          <div className="grid grid-cols-1 gap-5 empty:hidden sm:grid-cols-2">
            {inGit && (
              <SelectField
                label={t('git.fields.branch')}
                value={inGit.branch}
                onChange={(branch) => void look({ ...inGit, branch })}
                options={[...new Set([inGit.branch, ...branches])].map((branch) => ({ value: branch, label: branch }))}
                error={errors.fields.branch}
                disabled={busy !== undefined}
              />
            )}
            {places.length > 1 && (
              <SelectField
                label={t('git.fields.folder')}
                value={found.folder}
                onChange={(folder) => void (found.upload === undefined ? look({ ...found, folder }) : lookUpload(found.look, found.upload, folder))}
                options={places.map((folder) => ({ value: folder, label: folder === '' ? t('git.fields.mainFolder') : folder }))}
                error={errors.fields.folder}
                disabled={busy !== undefined}
              />
            )}
          </div>
          <p role="status" className="flex min-w-0 items-baseline gap-3 text-sm text-muted empty:hidden">
            {busy !== undefined ? (
              <span className="animate-pulse">{t('git.fields.looking')}</span>
            ) : (
              inGit && (
                <>
                  <span className="font-mono text-xs text-ink">{short(inGit.look.commit.hash)}</span>
                  <span className="min-w-0 flex-1 truncate">{inGit.look.commit.message}</span>
                  {inGit.look.commit.at && <span className="shrink-0 text-xs">{formatDateTime(locale, inGit.look.commit.at)}</span>}
                </>
              )
            )}
          </p>
        </>
      )}
    </div>
  )
}
