import { useCallback, useEffect, useId, useMemo, useRef, useState, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { StackCheck, StackCheckService, StackRelease, StackRepository, StackSource, StackText } from '../api/schema.ts'
import { AlertIcon, CheckIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CheckField, FormError } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { CodeEditor, type EditorHandle } from '../editor/CodeEditor.tsx'
import { OpenFile } from '../editor/OpenFile.tsx'
import { DomainFields, useDomainMessages, type DomainMessages } from '../domains/DomainFields.tsx'
import { prepare } from '../domains/give.ts'
import { fieldsFor, likelyPort, noDomain, serviceFor } from '../domains/names.ts'
import { useServices } from '../domains/useServices.ts'
import { acceptance } from '../git/Approval.tsx'
import { inRepository, short } from '../git/providers.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatDateTime } from '../lib/format.ts'
import { nameIn } from '../projects/names.ts'
import { NameField, ProjectPicker } from '../projects/NewIn.tsx'
import { useProjects } from '../projects/state.tsx'
import { useAddressed } from '../router/router.tsx'
import { Access } from './Access.tsx'
import { stackPath } from './controls.tsx'
import { useDraft, type StackDraft } from './drafts.tsx'
import { noStackErrors, portText, stackErrors, stackName, type StackErrors } from './problems.ts'
import { linesOf, Spots } from './Spots.tsx'
import { Variables } from './Variables.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

const example = `services:
  web:
    image: nginx:alpine
    ports:
      - "8080:80"
    volumes:
      - site:/usr/share/nginx/html
    restart: unless-stopped

volumes:
  site:
`

function Names({ title, names, tone }: { title: string; names: readonly string[]; tone?: 'warn' }) {
  if (names.length === 0) {
    return null
  }
  return (
    <div>
      <h3 className={cx('text-sm', tone === 'warn' ? 'font-medium text-warn' : 'text-muted')}>{title}</h3>
      <ul className="mt-1 flex flex-col gap-0.5">
        {names.map((name) => (
          <li key={name} className="font-mono text-xs break-all text-ink">
            {name}
          </li>
        ))}
      </ul>
    </div>
  )
}

/** What the server says about a text without mistakes. */
interface Reviewed {
  check: StackCheck
  /** Whether a project that the panel does not have has the name of the new stack. */
  outside: boolean
}

/** What the deployment of the text would do. */
function Review({ reviewed: { check, outside } }: { reviewed: Reviewed }) {
  const { t } = useI18n()
  return (
    <Card role="status" aria-label={t('stacks.review.title')}>
      <CardHeader title={t('stacks.review.title')} icon={<CheckIcon className="size-4 text-ok" />} />
      <CardBody className="flex flex-col gap-4">
        <p className="text-sm text-ink">{t('stacks.review.good')}</p>
        <ul className="divide-y divide-line">
          {check.services.map((service) => (
            <li key={service.name} className="py-2 first:pt-0 last:pb-0">
              <p className="flex items-baseline justify-between gap-3 text-sm">
                <span className="min-w-0 truncate font-medium text-ink">{service.name}</span>
                <span className="shrink-0 text-xs text-muted">{t('stacks.review.replicas', { count: service.replicas })}</span>
              </p>
              <p className={cx('mt-0.5 text-xs break-all text-muted', !service.built && 'font-mono')}>{service.built ? t('git.repository.built') : service.image}</p>
            </li>
          ))}
        </ul>
        {outside && <p className="text-sm text-warn">{t('stacks.confirm.import')}</p>}
        {check.access.length > 0 && (
          <div>
            <h3 className="mb-1 text-sm font-medium text-warn">{t('stacks.review.access')}</h3>
            <Access access={check.access} />
          </div>
        )}
        <Names title={t('stacks.review.ports')} names={check.ports.map(portText)} tone="warn" />
        <Names title={t('stacks.review.removed')} names={check.removed} tone="warn" />
        <Names title={t('stacks.review.unset')} names={check.unset} tone="warn" />
        <Names title={t('stacks.review.missing')} names={check.missing} />
        <Names title={t('stacks.review.disabled')} names={check.disabled} />
      </CardBody>
    </Card>
  )
}

function same(text: Pick<StackText, 'file' | 'variables'>, draft: Pick<StackText, 'file' | 'variables'>): boolean {
  return text.file === draft.file && text.variables === draft.variables
}

interface Version {
  name: string
  text: StackText
  help?: string
}

/** The texts that the panel remembers, to go back to one of them. */
function Versions({ versions, draft, onLoad }: { versions: readonly Version[]; draft: StackDraft; onLoad: (text: StackText) => void }) {
  const { t, locale } = useI18n()
  return (
    <Card role="group" aria-label={t('stacks.versions.title')}>
      <CardHeader title={t('stacks.versions.title')} />
      <CardBody>
        <ul className="divide-y divide-line">
          {versions.map((version) => (
            <li key={version.name} className="flex items-center gap-3 py-2 first:pt-0 last:pb-0">
              <div className="min-w-0 flex-1">
                <p className="text-sm text-ink">{version.name}</p>
                <p className="text-xs text-muted">{formatDateTime(locale, version.text.at)}</p>
                {version.help && <p className="text-xs text-warn">{version.help}</p>}
              </div>
              {same(version.text, draft) ? (
                <span className="text-xs text-muted">{t('stacks.versions.shown')}</span>
              ) : (
                <Button size="sm" onClick={() => onLoad(version.text)} aria-label={t('stacks.versions.loadName', { name: version.name })}>
                  {t('stacks.versions.load')}
                </Button>
              )}
            </li>
          ))}
        </ul>
      </CardBody>
    </Card>
  )
}

interface StackFormProps {
  /**
   * - new: a stack that does not exist. The person writes its name.
   * - import: a project of Docker Compose that the panel does not have.
   * - edit: a stack of the panel, with its texts.
   */
  mode: 'new' | 'import' | 'edit'
  name?: string
  source?: StackSource
  /** The state of the last deployment. */
  state?: string
  /** Where its code is, when it has a repository. */
  repository?: StackRepository | null
  /** The release that works now. */
  release?: StackRelease | null
}

/** What the person has to know before a deployment. */
interface Warning {
  kind: 'import' | 'ports' | 'removed' | 'unset' | 'changed' | 'access'
  names: readonly string[]
}

/** The file and the variables of a stack, to review them and to deploy them. */
export function StackForm({ mode, name = '', source, state, repository, release }: StackFormProps) {
  const i18n = useI18n()
  const { id: server, call, go } = useServer()
  const { t } = i18n
  const toast = useToast()
  const initial: StackDraft = { name, file: source?.last.file ?? '', variables: source?.last.variables ?? '', base: source?.last.at ?? '' }
  const { draft, restored, change, reset } = useDraft(mode === 'new' ? `${server}` : `${server}/${mode}/${name}`, initial)
  const projects = useProjects()
  // The page of a project opens the form with it.
  const [asked, setAsked] = useAddressed<string>('project', '')
  const project = projects.list.find((item) => String(item.id) === (asked || draft.project))
  const prefix = mode === 'new' ? (project?.prefix ?? '') : ''
  /** The whole name. */
  const called = nameIn(prefix, draft.name)
  const stacks = useQuery(useCallback(() => (mode === 'new' ? call('stacksList') : Promise.resolve([])), [call, mode]))
  const taken = useMemo(() => stacks.data && new Set(stacks.data.map((stack) => stack.name)), [stacks.data])
  const [pull, setPull] = useState(false)
  const [recreate, setRecreate] = useState(false)
  const [errors, setErrors] = useState(noStackErrors)
  const [reviewed, setReviewed] = useState<Reviewed>()
  const [work, setWork] = useState<'checking' | 'deploying'>()
  const [warnings, setWarnings] = useState<readonly Warning[]>([])
  const [replacement, setReplacement] = useState<StackText>()
  const fileEditor = useRef<EditorHandle>(null)
  const variablesEditor = useRef<EditorHandle>(null)
  const nameField = useRef<HTMLInputElement>(null)
  const result = useRef<HTMLDivElement>(null)
  const top = useRef<HTMLDivElement>(null)
  const id = useId()
  const messagesOf = useDomainMessages()
  const [wrongDomain, setWrongDomain] = useState<DomainMessages>({})
  const domain = draft.domain ?? noDomain
  const named = mode === 'new' && domain.host.trim() !== ''
  const found = useServices(named && draft.file.trim() !== '' ? { file: draft.file, variables: draft.variables } : undefined)
  /** The file of the repository that each deployment reads again. Nobody writes it here. */
  const outside = repository?.file ?? ''

  const versions: Version[] = []
  if (source && outside !== '') {
    versions.push({ name: t('stacks.versions.last'), text: source.last })
  } else if (source) {
    const { last, deployed, previous } = source
    if (!deployed || !same(last, deployed)) {
      versions.push({ name: t('stacks.versions.last'), text: last, help: state === 'failed' || state === 'interrupted' ? t('stacks.versions.lastHelp') : undefined })
    }
    if (deployed) {
      versions.push({ name: t('stacks.versions.deployed'), text: deployed })
    }
    if (previous) {
      versions.push({ name: t('stacks.versions.previous'), text: previous })
    }
  }
  /** Whether a text is the one of the form. The file of a repository changes there, and not here. */
  const shown = (text: StackText) => (outside === '' ? same(text, draft) : text.variables === draft.variables)
  const dirty = mode === 'edit' ? !versions.some((version) => shown(version.text)) : draft.file !== '' || draft.variables !== ''

  // The browser asks before it closes a page with something that is not saved.
  useEffect(() => {
    if (!dirty) {
      return
    }
    const ask = (event: BeforeUnloadEvent) => event.preventDefault()
    addEventListener('beforeunload', ask)
    return () => removeEventListener('beforeunload', ask)
  }, [dirty])

  const edit = (part: Partial<StackDraft>) => {
    // The draft keeps its project, also when the address had it.
    change({ project: asked || draft.project, ...part })
    // What the server said was about another text.
    setReviewed(undefined)
    setErrors(noStackErrors)
    setWrongDomain({})
  }

  const show = () => requestAnimationFrame(() => result.current?.scrollIntoView({ block: 'nearest' }))

  const fail = (error: unknown) => {
    const found = stackErrors(error, draft, i18n)
    setErrors(found)
    setReviewed(undefined)
    lead(found)
  }

  /** Takes the person to the first thing that is wrong, and shows what it is. */
  const lead = (found: StackErrors) =>
    requestAnimationFrame(() => {
      if (found.name !== undefined) {
        nameField.current?.focus()
        return
      }
      const [part, spots, editor] = found.file.length > 0 ? ['file', found.file, fileEditor] : ['variables', found.variables, variablesEditor]
      const line = spots.find((spot) => spot.line !== undefined)?.line
      if (line !== undefined) {
        editor.current?.goTo(line)
      }
      const message = spots.length > 0 ? document.getElementById(`${id}-${part}`) : result.current
      message?.scrollIntoView({ block: 'nearest' })
    })

  /** Reviews the text with the server. It returns nothing when something is wrong. */
  const review = async (): Promise<Reviewed | undefined> => {
    const missing = {
      name: draft.name === '' ? 'required' : stackName.test(called) ? undefined : 'invalid_format',
      file: draft.file.trim() === '' && outside === '' ? 'required' : undefined,
    }
    const refuse = (found: StackErrors) => {
      setReviewed(undefined)
      setErrors(found)
      lead(found)
      return undefined
    }
    if (missing.name || missing.file) {
      return refuse({
        ...noStackErrors,
        name: missing.name && i18n.fieldProblem('stackName', missing.name),
        file: missing.file ? [{ line: undefined, field: '', message: i18n.fieldProblem('stackFile', missing.file), detail: undefined }] : [],
      })
    }
    setErrors(noStackErrors)
    try {
      const check = await call('stacksCheck', { body: { name: called, file: outside === '' ? draft.file : '', variables: draft.variables } })
      // What the deployment deletes makes no sense for a new stack, unless
      // the person knows that something has its name.
      const there = mode === 'new' ? (await call('stacksList')).find((stack) => stack.name === called) : undefined
      if (there?.managed) {
        return refuse({ ...noStackErrors, name: i18n.fieldProblem('stackName', 'taken') })
      }
      return { check, outside: there !== undefined }
    } catch (error) {
      fail(error)
      return undefined
    }
  }

  const onReview = async () => {
    setWork('checking')
    const found = await review()
    setReviewed(found)
    setWork(undefined)
    if (found) {
      show()
    }
  }

  /** The service and the port that the domain goes to, as the server read the file. */
  const goalOf = (known: readonly StackCheckService[]) => {
    const service = serviceFor(known, domain.service)
    return { service: service?.name ?? '', port: domain.port ?? likelyPort(service?.ports ?? []) }
  }

  const services = reviewed?.check.services ?? found
  const goal = goalOf(services)

  /** Gets the server ready for the domain, before the stack exists. It returns whether the stack can go on. */
  const openDomain = async (known: readonly StackCheckService[]): Promise<boolean> => {
    if (!named) {
      return true
    }
    const { service, port } = goalOf(known)
    const wrong = messagesOf(service === '' ? { service: 'required' } : await prepare(call, domain, port))
    if (Object.keys(wrong).length === 0) {
      setWrongDomain({})
      return true
    }
    // The page has to show it before the focus goes there.
    flushSync(() => {
      setWrongDomain(wrong)
      setWarnings([])
      setWork(undefined)
    })
    requestAnimationFrame(() => top.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus())
    return false
  }

  /** What to accept is the access of a file that the person does not write here. */
  const deploy = async (imports: boolean, known: readonly StackCheckService[], accepted?: StackCheck) => {
    setWork('deploying')
    const texts = { file: outside === '' ? draft.file : '', variables: draft.variables }
    try {
      if (!(await openDomain(known))) {
        return
      }
      if (mode === 'edit') {
        await call('stacksUpdate', { path: { name }, body: { ...texts, pull, recreate, ...(accepted ? acceptance(accepted) : {}) } })
      } else {
        await call('stacksCreate', { body: { ...texts, name: called, import: imports, ...(mode === 'new' && project ? { project: project.id } : {}) } })
      }
      if (named) {
        // The stack works without it, and its page can add it.
        const { service, port } = goalOf(known)
        const fields = fieldsFor({ kind: 'service', stack: called, service }, domain, port)
        await call('domainsCreate', { body: fields }).catch((error: unknown) => toast.failure(error, t('domains.notAdded', { name: fields.host })))
      }
      reset()
      toast.success(t('stacks.form.started', { name: called }))
      go(stackPath(called))
    } catch (error) {
      setWork(undefined)
      if (error instanceof ApiError && error.code === 'stack.exists_outside') {
        // Somebody created it a moment ago. The stack can take it, if the person wants.
        setWarnings((current) => [{ kind: 'import', names: [] }, ...current])
        return
      }
      setWarnings([])
      fail(error)
    }
  }

  const onDeploy = async () => {
    setWork('deploying')
    const found = await review()
    if (!found) {
      setWork(undefined)
      return
    }
    const { check, outside } = found
    const ask: Warning[] = []
    if (outside) {
      ask.push({ kind: 'import', names: [] })
    }
    if (mode === 'edit') {
      // If the server does not answer now, it does not answer the deployment.
      const now = await call('stacksSource', { path: { name } }).catch(() => undefined)
      if (now && now.last.at !== draft.base && !shown(now.last)) {
        ask.push({ kind: 'changed', names: [] })
      }
    }
    if (check.ports.length > 0) {
      ask.push({ kind: 'ports', names: check.ports.map(portText) })
    }
    if (check.removed.length > 0) {
      ask.push({ kind: 'removed', names: check.removed })
    }
    if (check.unset.length > 0) {
      ask.push({ kind: 'unset', names: check.unset })
    }
    if (repository?.file && check.access.length > 0) {
      ask.push({ kind: 'access', names: check.access.map(({ field }) => field) })
    }
    setReviewed(found)
    setWarnings(ask)
    if (ask.length > 0) {
      setWork(undefined)
      return
    }
    await deploy(mode === 'import', check.services)
  }

  const load = (text: StackText) => edit({ file: text.file, variables: text.variables, base: source?.last.at ?? '' })
  const importing = mode === 'import' || warnings.some((warning) => warning.kind === 'import')
  const removes = warnings.some((warning) => warning.kind === 'removed')

  // A new stack has nothing beside its file until the server reviews it.
  const beside = mode === 'edit' || versions.length > 1 || errors.form !== undefined || reviewed !== undefined

  const notices: ReactNode = restored && dirty && (
    <p className="mb-4 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">
      {t('stacks.form.restoredDraft')}
      <button
        type="button"
        onClick={() => {
          reset(initial)
          setReviewed(undefined)
          setErrors(noStackErrors)
        }}
        className="cursor-pointer rounded font-medium underline underline-offset-2"
      >
        {t('stacks.form.discard')}
      </button>
    </p>
  )

  return (
    <>
      {notices}
      <div className={cx('grid grid-cols-1 items-start gap-6', beside && 'lg:grid-cols-[minmax(0,1fr)_21rem]')}>
        <div className="flex min-w-0 flex-col gap-5">
          {mode === 'new' && (
            <div ref={top} className="grid max-w-3xl grid-cols-1 items-start gap-5 sm:grid-cols-2">
              <ProjectPicker
                projects={projects}
                value={project ? String(project.id) : ''}
                onChange={(next) => {
                  setAsked('')
                  edit({ project: next })
                }}
              />
              <NameField
                label={t('stacks.form.name')}
                field={nameField}
                value={draft.name}
                onChange={(next) => edit({ name: next })}
                prefix={prefix}
                lower
                taken={taken}
                error={errors.name}
                help={t('stacks.form.nameHelp')}
                maxLength={63}
              />
              <DomainFields
                draft={domain}
                onChange={(part) => edit({ domain: { ...domain, ...part } })}
                messages={wrongDomain}
                port={goal.port}
                services={services.map((service) => service.name)}
                service={goal.service}
              />
            </div>
          )}
          {repository && (
            <p className="rounded-xl bg-info-soft px-4 py-3 text-sm text-info">
              {outside !== '' && `${t('git.repository.fileOutside', { file: outside })} `}
              {!inRepository(repository)
                ? t('git.upload.sameCode')
                : release
                  ? t('git.repository.sameCode', { hash: short(release.commit.hash) })
                  : t('git.repository.lastCode')}
            </p>
          )}
          <div className="flex flex-col gap-2">
            {outside !== '' ? (
              <pre tabIndex={0} aria-label={t('stacks.form.file')} className="max-h-[60dvh] overflow-auto rounded-xl border border-line bg-surface px-5 py-4 font-mono text-xs leading-5 text-ink">
                {source?.last.file}
              </pre>
            ) : (
              <CodeEditor
                label={t('stacks.form.file')}
                language="yaml"
                value={draft.file}
                onChange={(file) => edit({ file })}
                marked={linesOf(errors.file)}
                invalid={errors.file.length > 0}
                describedBy={errors.file.length > 0 ? `${id}-file` : undefined}
                // The rest of the page and the buttons fit in the screen with it.
                className={cx('min-h-72', mode === 'new' ? 'h-[calc(100dvh-37.5rem)]' : 'h-[calc(100dvh-29.5rem)]')}
                handle={fileEditor}
                aside={
                  <>
                    {mode === 'new' && draft.file === '' && (
                      <Button variant="ghost" size="sm" onClick={() => edit({ file: example })}>
                        {t('stacks.form.example')}
                      </Button>
                    )}
                    <OpenFile
                      onOpen={(file) => edit({ file })}
                      onRefuse={(message) => setErrors({ ...noStackErrors, file: [{ line: undefined, field: '', message, detail: undefined }] })}
                    />
                  </>
                }
              />
            )}
            <Spots id={`${id}-file`} spots={errors.file} editor={fileEditor} />
          </div>
          <Variables
            id={`${id}-variables`}
            value={draft.variables}
            onChange={(variables) => edit({ variables })}
            spots={errors.variables}
            help={t('stacks.form.variablesHelp')}
            placeholder="TAG=1.29"
            editor={variablesEditor}
          />
        </div>
        <div className="flex min-w-0 flex-col gap-5">
          {mode === 'edit' && (
            <div className="flex flex-col gap-3">
              <CheckField label={t('stacks.form.pull')} help={t('stacks.form.pullHelp')} checked={pull} onChange={(event) => setPull(event.target.checked)} />
              <CheckField label={t('stacks.form.recreate')} help={t('stacks.form.recreateHelp')} checked={recreate} onChange={(event) => setRecreate(event.target.checked)} />
            </div>
          )}
          {versions.length > 1 && <Versions versions={versions} draft={draft} onLoad={(text) => (dirty ? setReplacement(text) : load(text))} />}
          <div ref={result} className="flex scroll-mb-20 flex-col gap-5 empty:hidden">
            {errors.form && <FormError message={errors.form} detail={errors.detail} />}
            {reviewed && <Review reviewed={reviewed} />}
          </div>
        </div>
      </div>
      <div className="sticky bottom-0 z-10 mt-4 flex justify-end gap-2 border-t border-line bg-canvas py-3">
        <Button onClick={() => void onReview()} disabled={work !== undefined}>
          {t(work === 'checking' ? 'stacks.form.checking' : 'stacks.form.check')}
        </Button>
        <Button variant="primary" onClick={() => void onDeploy()} disabled={work !== undefined}>
          {t(work === 'deploying' ? 'stacks.form.deploying' : 'stacks.form.deploy')}
        </Button>
      </div>

      <Modal open={warnings.length > 0} onClose={() => setWarnings([])} title={t('stacks.confirm.title', { name: called })}>
        <ModalBody>
          <ul className="flex flex-col gap-3">
            {warnings.map((warning) => (
              <li key={warning.kind} className="flex items-start gap-2.5 text-sm text-ink">
                <AlertIcon className="mt-0.5 size-4 shrink-0 text-warn" />
                <span className="min-w-0 break-words">{t(`stacks.confirm.${warning.kind}`, { names: warning.names.join(', ') })}</span>
              </li>
            ))}
          </ul>
        </ModalBody>
        <ModalFooter>
          <Button onClick={() => setWarnings([])} data-autofocus>
            {t('common.cancel')}
          </Button>
          <Button variant={removes ? 'danger' : 'primary'} disabled={work !== undefined} onClick={() => void deploy(importing, reviewed?.check.services ?? [], repository?.file ? reviewed?.check : undefined)}>
            {t(work === 'deploying' ? 'stacks.form.deploying' : importing && mode === 'new' ? 'stacks.confirm.submitImport' : 'stacks.confirm.submit')}
          </Button>
        </ModalFooter>
      </Modal>
      <Modal open={replacement !== undefined} onClose={() => setReplacement(undefined)} title={t('stacks.versions.replaceTitle')}>
        {replacement && (
          <Confirm
            body={t('stacks.versions.replaceBody')}
            submit={t('stacks.versions.replaceSubmit')}
            submitting={t('stacks.versions.replaceSubmit')}
            onClose={() => setReplacement(undefined)}
            onConfirm={async () => load(replacement)}
          />
        )}
      </Modal>
    </>
  )
}
