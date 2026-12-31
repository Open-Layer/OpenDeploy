import { useCallback, useEffect, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackAccess, StackDeployment, StackDetail, StackRelease, StackRepository } from '../api/schema.ts'
import { LogsIcon, PencilIcon, RestartIcon, UploadIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Fact, FactLine, Facts } from '../components/ui/Facts.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { withExitCode } from '../lib/dockerWords.ts'
import { formatDateTime } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { Access } from '../stacks/Access.tsx'
import { stateTones } from '../stacks/Deployment.tsx'
import { accessIn, subjectOf } from '../stacks/problems.ts'
import { Automatic } from './Automatic.tsx'
import { BuildLog } from './BuildLog.tsx'
import { ChangeRepository } from './ChangeRepository.tsx'
import { commitPage, inRepository, repositoryPage, serverName, short } from './providers.ts'
import { builderName } from './WayField.tsx'

/** A link to a page of the server of the repository. */
function Outside({ href, children }: { href: string; children: string }) {
  return (
    <a href={href} target="_blank" rel="noreferrer" className="rounded break-all hover:text-accent hover:underline">
      {children}
    </a>
  )
}

interface ReleaseProps {
  release: StackRelease
  repository: StackRepository
  /** Whether it is the one that works now. */
  current: boolean
  open: boolean
  onLog: (() => void) | undefined
  onReturn: (() => void) | undefined
  stack: string
}

function Release({ release, repository, current, open, onLog, onReturn, stack }: ReleaseProps) {
  const i18n = useI18n()
  const { t, locale, problem: messageOf } = i18n
  const { number, state, commit, origin, user, goesBack, startedAt, problem } = release
  const subject = problem && subjectOf(problem, i18n)
  // One of before can be of code that somebody uploaded, and has no branch.
  const linked = inRepository(repository) && release.branch !== ''
  const who = origin === 'push' ? t('git.history.push', { branch: release.branch }) : goesBack > 0 ? t('git.history.goesBack', { number: goesBack, name: user }) : t('git.history.by', { name: user })
  return (
    <li className="py-4 first:pt-0 last:pb-0">
      <div className="flex flex-wrap items-start gap-x-4 gap-y-2">
        <div className="min-w-0 flex-1 basis-64">
          <div className="flex flex-wrap items-center gap-2">
            <h3 className="text-sm font-semibold text-ink tabular-nums">{t('git.history.number', { number })}</h3>
            {current ? (
              <Badge tone="ok" dot>
                {t('git.history.current')}
              </Badge>
            ) : (
              state !== 'deployed' && (
                <Badge tone={stateTones[state]} dot={state === 'deploying' ? 'pulse' : false}>
                  {t(`git.history.states.${state}`)}
                </Badge>
              )
            )}
          </div>
          {commit.hash !== '' && (
            <p className="mt-1 text-sm break-words text-ink">
              <span className="font-mono text-xs text-muted">
                {linked ? <Outside href={commitPage(repository, commit.hash)}>{short(commit.hash)}</Outside> : short(commit.hash)}
              </span>{' '}
              {commit.message}
            </p>
          )}
          <p className="mt-0.5 text-xs text-muted">
            <FactLine>
              {who}
              {formatDateTime(locale, startedAt)}
            </FactLine>
          </p>
          {problem && state === 'failed' && (
            <div className="mt-2 text-sm text-danger">
              <p>{[subject, messageOf(problem.code)].filter(Boolean).join(': ')}</p>
              {problem.detail !== '' && !problem.code.startsWith('build.') && !problem.code.startsWith('git.') && (
                <p className="mt-1 max-h-32 overflow-y-auto font-mono text-xs break-words whitespace-pre-wrap">{withExitCode(problem.detail, t)}</p>
              )}
            </div>
          )}
        </div>
        <div className="flex flex-wrap items-center gap-1">
          {onLog && (
            <Button variant="ghost" size="sm" aria-expanded={open} aria-label={t('git.log.title', { number })} onClick={onLog}>
              <LogsIcon className="size-4" />
              {t(open ? 'git.log.hide' : 'git.log.show')}
            </Button>
          )}
          {onReturn && (
            <Button variant="ghost" size="sm" aria-label={t('git.history.returnTo', { number })} onClick={onReturn}>
              <RestartIcon className="size-4" />
              {t('git.history.return')}
            </Button>
          )}
        </div>
      </div>
      {open && (
        <div className="mt-3">
          <BuildLog stack={stack} release={number} running={state === 'deploying'} />
        </div>
      )}
    </li>
  )
}

interface DeploymentsProps {
  stack: StackDetail
  repository: StackRepository
  /** The last deployment, as it goes. */
  deployment: StackDeployment | undefined
  reload: () => void
}

/** Where the code of a stack comes from, what a push does, and the deployments to go back to. */
export function Deployments({ stack, repository, deployment, reload }: DeploymentsProps) {
  const { t } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  const { name } = stack
  const list = useQuery(
    useCallback(() => call('stacksReleases', { path: { name } }), [call, name]),
    { refreshMs: 15_000 },
  )
  const [open, setOpen] = useState<number>()
  const [changing, setChanging] = useState(false)
  const [returning, setReturning] = useState<StackRelease>()
  /** The access that the file of that deployment gives to the stack, when the panel asks about it. */
  const [access, setAccess] = useState<readonly StackAccess[]>([])
  const askReturn = (release: StackRelease | undefined) => {
    setReturning(release)
    setAccess([])
  }

  // The history changes when a deployment starts and when it ends.
  const { reload: loadAgain } = list
  const moment = `${deployment?.startedAt}/${deployment?.state}`
  useEffect(() => loadAgain(), [moment, loadAgain])

  const secrets = can('secrets.read')
  const editable = can('resources.write') && secrets && !stack.self
  const deploying = deployment?.state === 'deploying'
  // The person wants to see the build that is running, until they close it.
  const running = deploying ? deployment.release : 0
  useEffect(() => {
    if (running > 0 && secrets) {
      setOpen(running)
    }
  }, [running, secrets])

  const releases = list.data ?? []
  const inGit = inRepository(repository)
  const title = t(inGit ? 'git.repository.title' : 'git.upload.title')
  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-1 items-start gap-4 lg:grid-cols-2">
        <Card role="group" aria-label={title}>
          <CardHeader
            title={title}
            aside={
              editable && (
                <Button variant="ghost" size="sm" disabled={deploying} onClick={() => setChanging(true)}>
                  {inGit ? <PencilIcon className="size-4" /> : <UploadIcon className="size-4" />}
                  {t(inGit ? 'git.repository.change' : 'git.upload.another')}
                </Button>
              )
            }
          />
          <CardBody>
            <Facts>
              {inGit && (
                <>
                  <Fact label={serverName(repository)}>
                    <Outside href={repositoryPage(repository)}>{repository.path}</Outside>
                  </Fact>
                  <Fact label={t('git.fields.branch')}>{repository.branch}</Fact>
                </>
              )}
              {!inGit && stack.release && <Fact label={t('git.upload.version')}>{[short(stack.release.commit.hash), stack.release.commit.message].filter(Boolean).join(' ')}</Fact>}
              {repository.folder !== '' && <Fact label={t('git.fields.folder')}>{repository.folder}</Fact>}
              <Fact label={t('stacks.form.file')}>{repository.file === '' ? t('git.repository.ofPanel') : t(inGit ? 'git.repository.ofRepository' : 'git.upload.ofCode', { file: repository.file })}</Fact>
              {/* The file of the panel says the Dockerfile, when there is one. */}
              {repository.file === '' && repository.builder !== '' && <Fact label={t('git.ways.label')}>{builderName(t, repository.builder)}</Fact>}
              {!editable && inGit && <Fact label={t('git.automatic.title')}>{t(repository.automatic ? 'git.automatic.on' : 'git.automatic.off')}</Fact>}
            </Facts>
          </CardBody>
        </Card>
        {editable && inGit && <Automatic stack={stack} repository={repository} reload={reload} />}
      </div>
      <Card role="group" aria-label={t('git.history.title')}>
        <CardHeader title={t('git.history.title')} />
        <CardBody>
          {list.loading ? (
            <CardSkeleton />
          ) : releases.length === 0 ? (
            <p className="text-sm text-muted">{t('git.history.empty')}</p>
          ) : (
            <ol className="divide-y divide-line">
              {releases.map((release) => {
                const current = release.number === stack.release?.number
                return (
                  <Release
                    key={release.number}
                    stack={name}
                    release={release}
                    repository={repository}
                    current={current}
                    open={open === release.number}
                    onLog={secrets ? () => setOpen(open === release.number ? undefined : release.number) : undefined}
                    // One that failed never worked: there is nothing to go back to.
                    onReturn={editable && !current && !deploying && release.state === 'deployed' ? () => askReturn(release) : undefined}
                  />
                )
              })}
            </ol>
          )}
        </CardBody>
      </Card>
      <Modal open={changing} onClose={() => setChanging(false)} size="lg" title={t(inGit ? 'git.repository.changeTitle' : 'git.upload.changeTitle')}>
        <ChangeRepository name={name} repository={repository} onClose={() => setChanging(false)} onDone={reload} />
      </Modal>
      <Modal open={returning !== undefined} onClose={() => askReturn(undefined)} title={t('git.history.returnTitle', { number: returning?.number ?? 0 })}>
        {returning && (
          <Confirm
            body={
              <>
                <p>{t('git.history.returnBody', { hash: short(returning.commit.hash) })}</p>
                {repository.automatic && <p className="mt-2">{t('git.history.returnAutomatic')}</p>}
              </>
            }
            submit={t('git.history.return')}
            submitting={t('stacks.form.deploying')}
            onClose={() => askReturn(undefined)}
            insist={{ code: 'stack.needs_approval', body: t('git.history.returnAccess'), submit: t('git.deploy.accessSubmit') }}
            onConfirm={async (acceptAccess) => {
              try {
                await call('stacksRollback', { path: { name, number: returning.number }, body: { acceptAccess } })
              } catch (error) {
                setAccess(accessIn(error))
                throw error
              }
              toast.success(t('stacks.form.started', { name }))
              reload()
            }}
          >
            {access.length > 0 && <Access access={access} />}
          </Confirm>
        )}
      </Modal>
    </div>
  )
}
