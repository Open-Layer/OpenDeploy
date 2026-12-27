import { useCallback, useEffect, useId, useRef, useState, type ClipboardEvent, type FormEvent, type ReactNode } from 'react'
import { ApiError, call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ContainerChange, ContainerConfig, FieldError } from '../api/schema.ts'
import { PlusIcon, TrashIcon } from '../components/icons.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalFooter } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { cx } from '../lib/cx.ts'
import { dockerWords } from '../lib/dockerWords.ts'
import { parseEnvText } from '../lib/envText.ts'
import { useSession } from '../session/SessionProvider.tsx'
import {
  asksForHostAccess,
  configOf,
  draftOf,
  newKey,
  sectionOf,
  sections,
  type Draft,
  type MountType,
  type PairRow,
  type Protocol,
  type RestartPolicy,
  type Row,
  type SectionName,
} from './draft.ts'
import { PullStatus } from './PullStatus.tsx'
import { pullImage, type PullState } from './pull.ts'

const input =
  'h-9 w-full min-w-0 rounded-lg border bg-surface px-2.5 text-sm text-ink placeholder:text-faint ' +
  'focus-visible:outline-2 focus-visible:outline-offset-0 focus-visible:outline-accent disabled:bg-raised disabled:text-muted'

interface CellProps {
  label: string
  value: string
  onChange: (value: string) => void
  /** What is wrong with it. */
  error: string | undefined
  placeholder?: string
  /** The identifier of a list of suggestions. */
  list?: string
  className?: string
  mono?: boolean
  /** Shows the name inside the field while it is empty, and not above it. It is for lists of names and values. */
  bare?: boolean
  onPaste?: (event: ClipboardEvent<HTMLInputElement>) => void
}

/** A field in a line of a list. */
function Cell({ label, value, onChange, error, placeholder, list, className, mono, bare, onPaste }: CellProps) {
  const id = useId()
  return (
    <div className={cx('min-w-0', className)}>
      {!bare && (
        <label htmlFor={`${id}-input`} className="mb-1 block truncate text-xs text-muted">
          {label}
        </label>
      )}
      <input
        id={`${id}-input`}
        aria-label={bare ? label : undefined}
        aria-invalid={error ? true : undefined}
        aria-describedby={error ? id : undefined}
        value={value}
        onChange={(event) => onChange(event.target.value)}
        onPaste={onPaste}
        placeholder={bare ? label : placeholder}
        list={list}
        spellCheck={false}
        autoCapitalize="none"
        autoComplete="off"
        className={cx(input, error ? 'border-danger' : 'border-line-strong', mono && 'font-mono text-[13px]')}
      />
      {error && (
        <p id={id} className="mt-1 text-xs text-danger">
          {error}
        </p>
      )}
    </div>
  )
}

interface PickProps<Value extends string> {
  label: string
  value: Value
  options: readonly { value: Value; label: string }[]
  onChange: (value: Value) => void
  className?: string
}

function Pick<Value extends string>({ label, value, options, onChange, className }: PickProps<Value>) {
  const id = useId()
  return (
    <div className={cx('min-w-0', className)}>
      <label htmlFor={id} className="mb-1 block truncate text-xs text-muted">
        {label}
      </label>
      <select id={id} value={value} onChange={(event) => onChange(event.target.value as Value)} className={cx(input, 'cursor-pointer border-line-strong')}>
        {options.map((option) => (
          <option key={option.value} value={option.value}>
            {option.label}
          </option>
        ))}
      </select>
    </div>
  )
}

interface RowsProps<Item extends Row> {
  rows: Item[]
  onChange: (rows: Item[]) => void
  /** A new and empty line. */
  create: () => Item
  add: string
  empty: string
  remove: string
  /** The fields have their names inside, and not above them. */
  bare?: boolean
  children: (row: Item, change: (part: Partial<Item>) => void, index: number) => ReactNode
}

/** A list of lines that a person adds and removes. */
function Rows<Item extends Row>({ rows, onChange, create, add, empty, remove, bare, children }: RowsProps<Item>) {
  return (
    <div>
      {rows.length === 0 && <p className="text-[13px] text-muted">{empty}</p>}
      <ul className="flex flex-col gap-2.5">
        {rows.map((row, index) => (
          <li key={row.key} className="flex items-start gap-2 rounded-lg max-sm:bg-raised max-sm:p-2.5">
            <div className="flex min-w-0 flex-1 flex-wrap items-start gap-2">
              {children(row, (part) => onChange(rows.map((other) => (other.key === row.key ? { ...other, ...part } : other))), index)}
            </div>
            <IconButton label={remove} onClick={() => onChange(rows.filter((other) => other.key !== row.key))} className={bare ? undefined : 'mt-5'}>
              <TrashIcon className="size-[18px]" />
            </IconButton>
          </li>
        ))}
      </ul>
      <Button size="sm" onClick={() => onChange([...rows, create()])} className="mt-3">
        <PlusIcon className="size-4" />
        {add}
      </Button>
    </div>
  )
}

const sectionTitles: Record<SectionName, MessageKey> = {
  general: 'containers.form.sections.general',
  env: 'containers.form.sections.env',
  ports: 'containers.form.sections.ports',
  mounts: 'containers.form.sections.mounts',
  networks: 'containers.form.sections.networks',
  limits: 'containers.form.sections.limits',
  advanced: 'containers.form.sections.advanced',
}

/**
 * The name of a field for its messages. Three fields are called "name", and
 * each one needs its own explanations.
 */
function messageName(field: string): string {
  if (field === 'name') {
    return 'containerName'
  }
  if (field.endsWith('].name')) {
    return field.startsWith('env') ? 'variable' : 'label'
  }
  return field.replace(/^.*\]\./, '')
}

interface ContainerFormProps {
  /** The container to change. Without it, the form creates one. */
  target?: { id: string; name: string; config: ContainerConfig }
  onClose: () => void
  /** Called with the name of the container after it worked. */
  onDone: (name: string, change: ContainerChange) => void
}

/** The form to create a container or to change one. */
export function ContainerForm({ target, onClose, onDone }: ContainerFormProps) {
  const { t, problem, fieldProblem } = useI18n()
  const { can } = useSession()
  const [draft, setDraft] = useState<Draft>(() => draftOf(target?.config))
  const [section, setSection] = useState<SectionName>('general')
  const [fresh, setFresh] = useState(false)
  const [problems, setProblems] = useState<FieldError[]>([])
  const [failure, setFailure] = useState<{ message: string; detail: string | undefined }>()
  const [busy, setBusy] = useState(false)
  const [pull, setPull] = useState<PullState>()
  const work = useRef<AbortController | undefined>(undefined)
  const body = useRef<HTMLDivElement>(null)
  const ids = useId()

  // Closing the form stops the download of the image.
  useEffect(() => () => work.current?.abort(), [])

  // Suggestions. The form works without them.
  const images = useQuery(useCallback(() => call('imagesList'), []))
  const volumes = useQuery(useCallback(() => call('volumesList'), []))
  const networks = useQuery(useCallback(() => call('networksList'), []))

  const change = (part: Partial<Draft>) => setDraft((current) => ({ ...current, ...part }))
  const errorOf = (field: string) => {
    const found = problems.find((item) => item.field === field)
    return found && fieldProblem(messageName(field), found.code)
  }

  /** Shows what is wrong, in the part of the form where the first problem is. */
  const showProblems = (found: FieldError[]) => {
    setProblems(found)
    const first = found[0]
    if (first) {
      setSection(sectionOf(first.field))
      requestAnimationFrame(() => body.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus())
    }
  }

  const send = async (config: ContainerConfig): Promise<ContainerChange> =>
    target
      ? call('containersUpdate', { path: { id: target.id }, query: { recreate: fresh }, body: config })
      : call('containersCreate', { body: config })

  const download = async (image: string, signal: AbortSignal) => {
    setPull({ layers: 0, done: 0, percent: 0 })
    try {
      await pullImage(image, signal, setPull)
    } finally {
      setPull(undefined)
    }
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setFailure(undefined)
    const { config, problems: found } = configOf(draft, target?.config)
    if (found.length > 0) {
      showProblems(found)
      return
    }
    setProblems([])
    setBusy(true)
    const controller = new AbortController()
    work.current = controller
    try {
      if (fresh) {
        await download(config.image, controller.signal)
      }
      let result: ContainerChange
      try {
        result = await send(config)
      } catch (error) {
        if (!(error instanceof ApiError) || error.code !== 'image.missing') {
          throw error
        }
        // Docker does not have the image yet. Get it, and try again.
        await download(config.image, controller.signal)
        result = await send(config)
      }
      onDone(config.name, result)
    } catch (error) {
      if (controller.signal.aborted) {
        return
      }
      setBusy(false)
      const fields = error instanceof ApiError ? (error.problem?.errors ?? []) : []
      if (fields.length > 0) {
        showProblems(fields)
      } else if (error instanceof ApiError && error.code === 'container.name_taken') {
        showProblems([{ field: 'name', code: 'taken' }])
      } else {
        setFailure({ message: problem(error instanceof ApiError ? error.code : 'unknown'), detail: dockerWords(error) })
      }
    }
  }

  const pairs = (field: 'env' | 'labels') => (
    <Rows<PairRow>
      bare
      rows={draft[field]}
      onChange={(rows) => change({ [field]: rows })}
      create={() => ({ key: newKey(), name: '', value: '' })}
      add={t(field === 'env' ? 'containers.form.env.add' : 'containers.form.labels.add')}
      empty={t(field === 'env' ? 'containers.form.env.empty' : 'containers.form.labels.empty')}
      remove={t('common.remove')}
    >
      {(row, changeRow, index) => (
        <>
          <Cell
            className="flex-1 basis-40"
            mono
            bare
            label={t('containers.form.pair.name')}
            value={row.name}
            onChange={(name) => changeRow({ name })}
            error={errorOf(`${field}[${index}].name`)}
            onPaste={(event) => {
              // The lines of a ".env" file become lines of the form.
              const entries = parseEnvText(event.clipboardData.getData('text'))
              if (field === 'env' && entries.length > 0) {
                event.preventDefault()
                const added = entries.map((entry) => ({ key: newKey(), ...entry }))
                change({ env: draft.env.flatMap((other) => (other.key === row.key ? added : [other])) })
              }
            }}
          />
          <Cell
            className="flex-1 basis-52"
            mono
            bare
            label={t('containers.form.pair.value')}
            value={row.value}
            onChange={(value) => changeRow({ value })}
            error={errorOf(`${field}[${index}].value`)}
          />
        </>
      )}
    </Rows>
  )

  const networkNames = [...new Set(['bridge', ...(networks.data ?? []).map((item) => item.name), ...draft.networks.map((row) => row.name)])].filter(
    (name) => name !== '' && (name !== 'host' || can('host.access') || draft.networks.some((row) => row.name === 'host')),
  )

  const parts: Record<SectionName, ReactNode> = {
    general: (
      <>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('containers.form.name')}
            name="name"
            value={draft.name}
            onChange={(event) => change({ name: event.target.value })}
            error={errorOf('name')}
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
            data-autofocus
          />
          <TextField
            label={t('containers.form.image')}
            name="image"
            value={draft.image}
            onChange={(event) => change({ image: event.target.value })}
            error={errorOf('image')}
            help={t('containers.form.imageHelp')}
            list={`${ids}-images`}
            placeholder="nginx:alpine"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
        </div>
        {target && (
          <CheckField
            label={t('containers.form.fresh')}
            help={t('containers.form.freshHelp')}
            checked={fresh}
            onChange={(event) => setFresh(event.target.checked)}
          />
        )}
        <div className="grid gap-4 sm:grid-cols-2">
          <SelectField<RestartPolicy>
            label={t('containers.form.restart')}
            value={draft.restartPolicy}
            onChange={(restartPolicy) => change({ restartPolicy })}
            error={errorOf('restartPolicy')}
            options={[
              { value: 'unless-stopped', label: t('containers.restart.unless-stopped') },
              { value: 'always', label: t('containers.restart.always') },
              { value: 'on-failure', label: t('containers.restart.on-failure') },
              { value: 'no', label: t('containers.restart.no') },
            ]}
          />
          {draft.restartPolicy === 'on-failure' && (
            <TextField
              label={t('containers.form.maxRetries')}
              optional
              inputMode="numeric"
              value={draft.maxRetries}
              onChange={(event) => change({ maxRetries: event.target.value })}
              error={errorOf('maxRetries')}
              help={t('containers.form.maxRetriesHelp')}
            />
          )}
        </div>
      </>
    ),
    env: (
      <>
        <p className="text-[13px] text-muted">{t('containers.form.env.help')}</p>
        {pairs('env')}
      </>
    ),
    ports: (
      <>
        <p className="text-[13px] text-muted">{t('containers.form.ports.help')}</p>
        <Rows
          rows={draft.ports}
          onChange={(ports) => change({ ports })}
          create={() => ({ key: newKey(), hostIp: '', hostPort: '', containerPort: '', protocol: 'tcp' as Protocol })}
          add={t('containers.form.ports.add')}
          empty={t('containers.form.ports.empty')}
          remove={t('common.remove')}
        >
          {(row, changeRow, index) => (
            <>
              <Cell
                className="flex-1 basis-28"
                label={t('containers.form.ports.host')}
                value={row.hostPort}
                onChange={(hostPort) => changeRow({ hostPort })}
                error={errorOf(`ports[${index}].hostPort`)}
              />
              <Cell
                className="flex-1 basis-28"
                label={t('containers.form.ports.container')}
                value={row.containerPort}
                onChange={(containerPort) => changeRow({ containerPort })}
                error={errorOf(`ports[${index}].containerPort`)}
              />
              <Pick<Protocol>
                className="max-w-24 basis-24"
                label={t('containers.form.ports.protocol')}
                value={row.protocol}
                onChange={(protocol) => changeRow({ protocol })}
                options={[
                  { value: 'tcp', label: 'TCP' },
                  { value: 'udp', label: 'UDP' },
                  { value: 'sctp', label: 'SCTP' },
                ]}
              />
              <Cell
                className="flex-1 basis-40"
                label={t('containers.form.ports.address')}
                value={row.hostIp}
                onChange={(hostIp) => changeRow({ hostIp })}
                error={errorOf(`ports[${index}].hostIp`)}
              />
            </>
          )}
        </Rows>
      </>
    ),
    mounts: (
      <>
        <p className="text-[13px] text-muted">{t('containers.form.mounts.help')}</p>
        <Rows
          rows={draft.mounts}
          onChange={(mounts) => change({ mounts })}
          create={() => ({ key: newKey(), type: 'volume' as MountType, source: '', target: '', readOnly: false })}
          add={t('containers.form.mounts.add')}
          empty={t('containers.form.mounts.empty')}
          remove={t('common.remove')}
        >
          {(row, changeRow, index) => (
            <>
              <Pick<MountType>
                className="basis-36 sm:max-w-40"
                label={t('containers.form.mounts.type')}
                value={row.type}
                onChange={(type) => changeRow({ type })}
                options={[
                  { value: 'volume', label: t('containers.mounts.volume') },
                  ...(can('host.access') || row.type === 'bind' ? [{ value: 'bind' as const, label: t('containers.mounts.bind') }] : []),
                  { value: 'tmpfs', label: t('containers.mounts.tmpfs') },
                ]}
              />
              {row.type !== 'tmpfs' && (
                <Cell
                  className="flex-1 basis-44"
                  mono
                  label={t(row.type === 'bind' ? 'containers.form.mounts.path' : 'containers.form.mounts.volume')}
                  value={row.source}
                  onChange={(source) => changeRow({ source })}
                  error={errorOf(`mounts[${index}].source`)}
                  list={row.type === 'volume' ? `${ids}-volumes` : undefined}
                />
              )}
              <Cell
                className="flex-1 basis-44"
                mono
                label={t('containers.form.mounts.target')}
                value={row.target}
                onChange={(target) => changeRow({ target })}
                error={errorOf(`mounts[${index}].target`)}
              />
              <label className="mt-5 flex h-9 cursor-pointer items-center gap-2 text-[13px] text-muted">
                <input
                  type="checkbox"
                  checked={row.readOnly}
                  onChange={(event) => changeRow({ readOnly: event.target.checked })}
                  className="size-4 cursor-pointer accent-accent"
                />
                {t('containers.form.mounts.readOnly')}
              </label>
            </>
          )}
        </Rows>
      </>
    ),
    networks: (
      <>
        <p className="text-[13px] text-muted">{t('containers.form.networks.help')}</p>
        <Rows
          rows={draft.networks}
          onChange={(rows) => change({ networks: rows })}
          create={() => ({ key: newKey(), name: networkNames.find((name) => !draft.networks.some((row) => row.name === name)) ?? 'bridge' })}
          add={t('containers.form.networks.add')}
          empty={t('containers.form.networks.empty')}
          remove={t('common.remove')}
        >
          {(row, changeRow, index) => (
            <>
              <Pick
                className="flex-1 basis-52"
                label={t('containers.form.networks.name')}
                value={row.name}
                onChange={(name) => changeRow({ name })}
                options={networkNames.map((name) => ({ value: name, label: name }))}
              />
              {index === 0 && draft.networks.length > 1 && (
                <span className="mt-5 flex h-9 items-center text-[13px] text-muted">{t('containers.form.networks.main')}</span>
              )}
            </>
          )}
        </Rows>
        {errorOf('networks') && (
          <p role="alert" className="text-[13px] text-danger">
            {errorOf('networks')}
          </p>
        )}
      </>
    ),
    limits: (
      <>
        <p className="text-[13px] text-muted">{t('containers.form.limits.help')}</p>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('containers.form.limits.memory')}
            optional
            inputMode="decimal"
            value={draft.memory}
            onChange={(event) => change({ memory: event.target.value })}
            error={errorOf('memoryBytes')}
            placeholder="512"
          />
          <TextField
            label={t('containers.form.limits.cpus')}
            optional
            inputMode="decimal"
            value={draft.cpus}
            onChange={(event) => change({ cpus: event.target.value })}
            error={errorOf('cpus')}
            help={t('containers.form.limits.cpusHelp')}
            placeholder="1.5"
          />
        </div>
      </>
    ),
    advanced: (
      <>
        <div className="grid gap-4 sm:grid-cols-2">
          <TextField
            label={t('containers.form.command')}
            optional
            value={draft.command}
            onChange={(event) => change({ command: event.target.value })}
            error={errorOf('command')}
            help={t('containers.form.commandHelp')}
            spellCheck={false}
            autoCapitalize="none"
            className="font-mono"
          />
          <TextField
            label={t('containers.form.entrypoint')}
            optional
            value={draft.entrypoint}
            onChange={(event) => change({ entrypoint: event.target.value })}
            error={errorOf('entrypoint')}
            spellCheck={false}
            autoCapitalize="none"
            className="font-mono"
          />
          <TextField
            label={t('containers.form.workingDir')}
            optional
            value={draft.workingDir}
            onChange={(event) => change({ workingDir: event.target.value })}
            error={errorOf('workingDir')}
            spellCheck={false}
            autoCapitalize="none"
            className="font-mono"
          />
          <TextField
            label={t('containers.form.user')}
            optional
            value={draft.user}
            onChange={(event) => change({ user: event.target.value })}
            error={errorOf('user')}
            help={t('containers.form.userHelp')}
            spellCheck={false}
            autoCapitalize="none"
          />
          <TextField
            label={t('containers.form.hostname')}
            optional
            value={draft.hostname}
            onChange={(event) => change({ hostname: event.target.value })}
            error={errorOf('hostname')}
            spellCheck={false}
            autoCapitalize="none"
          />
          <TextField
            label={t('containers.form.capDrop')}
            optional
            value={draft.capDrop}
            onChange={(event) => change({ capDrop: event.target.value })}
            error={errorOf('capDrop')}
            help={t('containers.form.capDropHelp')}
            spellCheck={false}
            className="font-mono"
          />
        </div>
        <div className="grid gap-3 sm:grid-cols-2">
          <CheckField label={t('containers.form.readOnly')} help={t('containers.form.readOnlyHelp')} checked={draft.readOnlyRootfs} onChange={(event) => change({ readOnlyRootfs: event.target.checked })} />
          <CheckField label={t('containers.form.init')} help={t('containers.form.initHelp')} checked={draft.init} onChange={(event) => change({ init: event.target.checked })} />
          <CheckField label={t('containers.form.tty')} help={t('containers.form.ttyHelp')} checked={draft.tty} onChange={(event) => change({ tty: event.target.checked })} />
          <CheckField label={t('containers.form.interactive')} help={t('containers.form.interactiveHelp')} checked={draft.interactive} onChange={(event) => change({ interactive: event.target.checked })} />
        </div>
        <fieldset className="border-t border-line pt-4">
          <legend className="float-left mb-3 w-full text-sm font-medium text-ink">{t('containers.form.labels.title')}</legend>
          <div className="clear-both">
            {Object.keys(draft.toolLabels).length > 0 && (
              <p className="mb-3 text-[13px] text-muted">{t('containers.form.labels.tools', { count: Object.keys(draft.toolLabels).length })}</p>
            )}
            {pairs('labels')}
          </div>
        </fieldset>
        {can('host.access') && (
          <fieldset className="border-t border-line pt-4">
            <legend className="float-left w-full text-sm font-medium text-ink">{t('containers.form.host.title')}</legend>
            <p className="clear-both mb-3 text-[13px] text-muted">{t('containers.form.host.help')}</p>
            <div className="grid gap-3 sm:grid-cols-2">
              <CheckField label={t('containers.form.host.privileged')} checked={draft.privileged} onChange={(event) => change({ privileged: event.target.checked })} />
              <CheckField label={t('containers.form.host.pid')} checked={draft.hostPid} onChange={(event) => change({ hostPid: event.target.checked })} />
              <CheckField label={t('containers.form.host.ipc')} checked={draft.hostIpc} onChange={(event) => change({ hostIpc: event.target.checked })} />
            </div>
            <div className="mt-4 sm:w-1/2 sm:pr-2">
              <TextField
                label={t('containers.form.host.capAdd')}
                optional
                value={draft.capAdd}
                onChange={(event) => change({ capAdd: event.target.value })}
                error={errorOf('capAdd')}
                placeholder="NET_ADMIN SYS_TIME"
                spellCheck={false}
                className="font-mono"
              />
            </div>
            <p className="mt-4 mb-2 text-[13px] font-medium text-ink">{t('containers.form.host.devices')}</p>
            <Rows
              rows={draft.devices}
              onChange={(devices) => change({ devices })}
              create={() => ({ key: newKey(), hostPath: '', containerPath: '', permissions: 'rwm' })}
              add={t('containers.form.host.addDevice')}
              empty={t('containers.form.host.noDevices')}
              remove={t('common.remove')}
            >
              {(row, changeRow, index) => (
                <>
                  <Cell className="flex-1 basis-40" mono label={t('containers.form.host.devicePath')} value={row.hostPath} onChange={(hostPath) => changeRow({ hostPath })} error={errorOf(`devices[${index}].hostPath`)} />
                  <Cell className="flex-1 basis-40" mono label={t('containers.form.host.deviceTarget')} value={row.containerPath} onChange={(containerPath) => changeRow({ containerPath })} error={errorOf(`devices[${index}].containerPath`)} />
                  <Cell className="basis-20" mono label={t('containers.form.host.devicePermissions')} value={row.permissions} onChange={(permissions) => changeRow({ permissions })} error={errorOf(`devices[${index}].permissions`)} />
                </>
              )}
            </Rows>
          </fieldset>
        )}
      </>
    ),
  }

  const wrongIn = new Set(problems.map((item) => sectionOf(item.field)))
  return (
    <form onSubmit={submit} noValidate>
      <div className="flex min-h-0 flex-col sm:flex-row">
        <nav aria-label={t('containers.form.parts')} className="flex shrink-0 gap-1 overflow-x-auto border-b border-line px-5 py-2 sm:w-48 sm:flex-col sm:overflow-visible sm:border-r sm:border-b-0 sm:py-3 sm:pr-3">
          {sections.map((name) => (
            <button
              key={name}
              type="button"
              aria-current={section === name ? 'true' : undefined}
              onClick={() => setSection(name)}
              className={cx(
                'flex shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-left text-[13px] font-medium whitespace-nowrap',
                section === name ? 'bg-raised text-ink' : 'text-muted hover:text-ink',
              )}
            >
              {t(sectionTitles[name])}
              {wrongIn.has(name) && <span className="size-1.5 rounded-full bg-danger" title={t('containers.form.wrong')} />}
            </button>
          ))}
        </nav>
        <div ref={body} className="flex min-h-0 flex-1 flex-col gap-4 overflow-y-auto px-5 py-4 sm:h-[min(30rem,60dvh)]">
          <FormError message={failure?.message} detail={failure?.detail} />
          {pull && <PullStatus image={draft.image.trim()} state={pull} />}
          {/* While it works, nothing of the form can change. */}
          <fieldset disabled={busy} className="flex flex-col gap-4">
            <legend className="sr-only">{t(sectionTitles[section])}</legend>
            {parts[section]}
          </fieldset>
        </div>
      </div>
      <datalist id={`${ids}-images`}>
        {(images.data ?? []).flatMap((image) => image.tags).map((tag) => (
          <option key={tag} value={tag} />
        ))}
      </datalist>
      <datalist id={`${ids}-volumes`}>
        {(volumes.data ?? []).filter((volume) => !volume.anonymous).map((volume) => (
          <option key={volume.name} value={volume.name} />
        ))}
      </datalist>
      <ModalFooter>
        <p className="mr-auto self-center text-[13px] text-muted">
          {asksForHostAccess(draft) ? <span className="text-warn">{t('containers.form.hostWarning')}</span> : target && t('containers.form.updateHelp')}
        </p>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy
            ? t(pull ? 'containers.form.pulling' : target ? 'common.saving' : 'containers.form.creating')
            : t(target ? 'common.save' : 'containers.form.create')}
        </Button>
      </ModalFooter>
    </form>
  )
}
