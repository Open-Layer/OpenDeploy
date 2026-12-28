import { useEffect, useId, useRef, useState, type ChangeEvent, type ReactNode, type RefObject } from 'react'
import { ApiError, call } from '../api/client.ts'
import type { StackCheck, StackSource, StackText } from '../api/schema.ts'
import { AlertIcon, CheckIcon, FileIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CheckField, FormError, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { CodeEditor, type EditorHandle } from '../editor/CodeEditor.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { navigate } from '../router/router.tsx'
import { stackPath } from './controls.tsx'
import { useDraft, type StackDraft } from './drafts.tsx'
import { noStackErrors, stackErrors, stackName, type Spot, type StackErrors } from './problems.ts'

/** The most that the API accepts for each text. */
const largest = 256 * 1024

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

/** What is wrong in a text. A click goes to the line. */
function Spots({ id, spots, editor }: { id: string; spots: readonly Spot[]; editor: RefObject<EditorHandle | null> }) {
  const { t } = useI18n()
  if (spots.length === 0) {
    return null
  }
  return (
    <ul id={id} role="alert" className="flex max-h-60 scroll-mb-20 flex-col gap-2 overflow-y-auto rounded-lg bg-danger-soft px-3 py-2.5 text-[13px] text-danger">
      {spots.map((spot, index) => (
        <li key={index} className="flex items-start gap-2">
          <AlertIcon className="mt-0.5 size-4 shrink-0" />
          <div className="min-w-0">
            <p>
              {spot.line !== undefined && (
                <>
                  <button type="button" onClick={() => editor.current?.goTo(spot.line ?? 1)} className="cursor-pointer rounded font-medium underline underline-offset-2">
                    {t('editor.line', { line: spot.line })}
                  </button>
                  {' · '}
                </>
              )}
              {spot.message}
            </p>
            {(spot.field !== '' || spot.detail) && (
              <p className="mt-0.5 font-mono text-xs break-words whitespace-pre-wrap">{[spot.field, spot.detail].filter(Boolean).join(': ')}</p>
            )}
          </div>
        </li>
      ))}
    </ul>
  )
}

function Names({ title, names, tone }: { title: string; names: readonly string[]; tone?: 'warn' }) {
  if (names.length === 0) {
    return null
  }
  return (
    <div>
      <h3 className={cx('text-[13px]', tone === 'warn' ? 'font-medium text-warn' : 'text-muted')}>{title}</h3>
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
        <p className="text-[13px] text-ink">{t('stacks.review.good')}</p>
        <ul className="divide-y divide-line">
          {check.services.map((service) => (
            <li key={service.name} className="py-2 first:pt-0 last:pb-0">
              <p className="flex items-baseline justify-between gap-3 text-sm">
                <span className="min-w-0 truncate font-medium text-ink">{service.name}</span>
                <span className="shrink-0 text-xs text-muted">{t('stacks.review.replicas', { count: service.replicas })}</span>
              </p>
              <p className="mt-0.5 font-mono text-xs break-all text-muted">{service.image}</p>
            </li>
          ))}
        </ul>
        {outside && <p className="text-[13px] text-warn">{t('stacks.confirm.import')}</p>}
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
}

/** What the person has to know before a deployment. */
interface Warning {
  kind: 'import' | 'removed' | 'unset' | 'changed'
  names: readonly string[]
}

/** The file and the variables of a stack, to review them and to deploy them. */
export function StackForm({ mode, name = '', source, state }: StackFormProps) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const toast = useToast()
  const initial: StackDraft = { name, file: source?.last.file ?? '', variables: source?.last.variables ?? '', base: source?.last.at ?? '' }
  const { draft, restored, change, reset } = useDraft(mode === 'new' ? '' : `${mode}/${name}`, initial)
  const [pull, setPull] = useState(false)
  const [recreate, setRecreate] = useState(false)
  const [errors, setErrors] = useState(noStackErrors)
  const [reviewed, setReviewed] = useState<Reviewed>()
  const [work, setWork] = useState<'checking' | 'deploying'>()
  const [warnings, setWarnings] = useState<readonly Warning[]>([])
  const [replacement, setReplacement] = useState<StackText>()
  const fileEditor = useRef<EditorHandle>(null)
  const variablesEditor = useRef<EditorHandle>(null)
  const chooser = useRef<HTMLInputElement>(null)
  const nameField = useRef<HTMLInputElement>(null)
  const result = useRef<HTMLDivElement>(null)
  const id = useId()

  const versions: Version[] = []
  if (source) {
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
  const dirty = mode === 'edit' ? !versions.some((version) => same(version.text, draft)) : draft.file !== '' || draft.variables !== ''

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
    change(part)
    // What the server said was about another text.
    setReviewed(undefined)
    setErrors(noStackErrors)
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
      name: draft.name === '' ? 'required' : stackName.test(draft.name) ? undefined : 'invalid_format',
      file: draft.file.trim() === '' ? 'required' : undefined,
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
      const check = await call('stacksCheck', { body: { name: draft.name, file: draft.file, variables: draft.variables } })
      // What the deployment deletes makes no sense for a new stack, unless
      // the person knows that something has its name.
      const there = mode === 'new' ? (await call('stacksList')).find((stack) => stack.name === draft.name) : undefined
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

  const deploy = async (imports: boolean) => {
    setWork('deploying')
    const texts = { file: draft.file, variables: draft.variables }
    try {
      if (mode === 'edit') {
        await call('stacksUpdate', { path: { name }, body: { ...texts, pull, recreate } })
      } else {
        await call('stacksCreate', { body: { ...texts, name: draft.name, import: imports } })
      }
      reset()
      toast.success(t('stacks.form.started', { name: draft.name }))
      navigate(stackPath(draft.name))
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
      if (now && now.last.at !== draft.base && !same(now.last, draft)) {
        ask.push({ kind: 'changed', names: [] })
      }
    }
    if (check.removed.length > 0) {
      ask.push({ kind: 'removed', names: check.removed })
    }
    if (check.unset.length > 0) {
      ask.push({ kind: 'unset', names: check.unset })
    }
    setReviewed(found)
    setWarnings(ask)
    if (ask.length > 0) {
      setWork(undefined)
      return
    }
    await deploy(mode === 'import')
  }

  const open = async (event: ChangeEvent<HTMLInputElement>) => {
    const chosen = event.target.files?.[0]
    // So that the same file can be chosen again.
    event.target.value = ''
    if (!chosen) {
      return
    }
    const refuse = (message: string) => setErrors({ ...noStackErrors, file: [{ line: undefined, field: '', message, detail: undefined }] })
    if (chosen.size > largest) {
      refuse(t('stacks.form.tooLarge', { size: formatBytes(locale, largest) }))
      return
    }
    try {
      const text = new TextDecoder('utf-8', { fatal: true }).decode(await chosen.arrayBuffer())
      edit({ file: text.replaceAll('\r\n', '\n') })
    } catch {
      refuse(t('stacks.form.unreadable'))
    }
  }

  const load = (text: StackText) => edit({ file: text.file, variables: text.variables, base: source?.last.at ?? '' })
  const lines = (spots: readonly Spot[]) => spots.flatMap((spot) => (spot.line === undefined ? [] : [spot.line]))
  const importing = mode === 'import' || warnings.some((warning) => warning.kind === 'import')
  const removes = warnings.some((warning) => warning.kind === 'removed')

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
      <div className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <div className="flex min-w-0 flex-col gap-5">
          {mode === 'new' && (
            <div className="max-w-md">
              <TextField
                label={t('stacks.form.name')}
                name="name"
                ref={nameField}
                value={draft.name}
                onChange={(event) => edit({ name: event.target.value })}
                error={errors.name}
                help={t('stacks.form.nameHelp')}
                maxLength={63}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
              />
            </div>
          )}
          <div className="flex flex-col gap-2">
            <CodeEditor
              label={t('stacks.form.file')}
              language="yaml"
              value={draft.file}
              onChange={(file) => edit({ file })}
              marked={lines(errors.file)}
              invalid={errors.file.length > 0}
              describedBy={errors.file.length > 0 ? `${id}-file` : undefined}
              // The rest of the page and the buttons fit in the screen with it.
              className={cx('min-h-72', mode === 'new' ? 'h-[calc(100dvh-28.5rem)]' : 'h-[calc(100dvh-26rem)]')}
              handle={fileEditor}
              aside={
                <>
                  {mode === 'new' && draft.file === '' && (
                    <Button variant="ghost" size="sm" onClick={() => edit({ file: example })}>
                      {t('stacks.form.example')}
                    </Button>
                  )}
                  <Button variant="ghost" size="sm" onClick={() => chooser.current?.click()}>
                    <FileIcon className="size-4" />
                    {t('stacks.form.open')}
                  </Button>
                  <input ref={chooser} type="file" accept=".yml,.yaml,application/yaml,text/yaml,text/plain" onChange={(event) => void open(event)} hidden />
                </>
              }
            />
            <Spots id={`${id}-file`} spots={errors.file} editor={fileEditor} />
          </div>
        </div>
        <div className="flex min-w-0 flex-col gap-5">
          <div className="flex flex-col gap-2">
            <CodeEditor
              label={t('stacks.form.variables')}
              language="env"
              value={draft.variables}
              onChange={(variables) => edit({ variables })}
              marked={lines(errors.variables)}
              invalid={errors.variables.length > 0}
              describedBy={errors.variables.length > 0 ? `${id}-variables` : undefined}
              className="h-40"
              placeholder="TAG=1.29"
              help={t('stacks.form.variablesHelp')}
              handle={variablesEditor}
              level={mode !== 'new'}
            />
            <Spots id={`${id}-variables`} spots={errors.variables} editor={variablesEditor} />
          </div>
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
      <div className="sticky bottom-0 z-10 -mx-1 mt-4 flex justify-end gap-2 border-t border-line bg-canvas px-1 py-3">
        <Button onClick={() => void onReview()} disabled={work !== undefined}>
          {t(work === 'checking' ? 'stacks.form.checking' : 'stacks.form.check')}
        </Button>
        <Button variant="primary" onClick={() => void onDeploy()} disabled={work !== undefined}>
          {t(work === 'deploying' ? 'stacks.form.deploying' : 'stacks.form.deploy')}
        </Button>
      </div>

      <Modal open={warnings.length > 0} onClose={() => setWarnings([])} title={t('stacks.confirm.title', { name: draft.name })}>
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
          <Button variant={removes ? 'danger' : 'primary'} disabled={work !== undefined} onClick={() => void deploy(importing)}>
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
