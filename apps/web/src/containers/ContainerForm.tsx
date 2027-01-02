import { useCallback, useEffect, useId, useMemo, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { flushSync } from 'react-dom'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ContainerChange, ContainerConfig, FieldError } from '../api/schema.ts'
import { ArrowRightIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalFooter } from '../components/ui/Modal.tsx'
import { Cell, Pick, Rows } from '../components/ui/Rows.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { DomainFields, useDomainMessages, type DomainMessages } from '../domains/DomainFields.tsx'
import { prepare } from '../domains/give.ts'
import { fieldsFor, likelyPort, noDomain } from '../domains/names.ts'
import { freePort, readPort } from '../git/application.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { MessageKey } from '../i18n/messages.ts'
import { cx } from '../lib/cx.ts'
import { dockerWords, withExitCode } from '../lib/dockerWords.ts'
import { parseEnvText } from '../lib/envText.ts'
import { meets } from '../networks/ports.ts'
import { QuickNetwork } from '../networks/QuickNetwork.tsx'
import { nameIn, volumeIn } from '../projects/names.ts'
import { NameField, ProjectPicker } from '../projects/NewIn.tsx'
import type { ProjectsState } from '../projects/state.tsx'
import { mainNetwork } from '../servers/engine.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import {
  asksForHostAccess,
  configOf,
  draftOf,
  newKey,
  sectionOf,
  sections,
  type Draft,
  type MountRow,
  type MountType,
  type PairRow,
  type PortRow,
  type Protocol,
  type RestartPolicy,
  type SectionName,
} from './draft.ts'
import { PullStatus } from './PullStatus.tsx'
import { pullImage, type PullState } from './pull.ts'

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
  target?: { name: string; config: ContainerConfig }
  /** The projects where a new one can go, and the one that the form starts with. */
  projects?: ProjectsState
  project?: string
  onClose: () => void
  /** Called with the name of the container after it worked. */
  onDone: (name: string, change: ContainerChange) => void
}

/** The form to create a container or to change one. */
export function ContainerForm({ target, projects, project: asked = '', onClose, onDone }: ContainerFormProps) {
  const { t, problem, fieldProblem } = useI18n()
  const { id, server, can, call } = useServer()
  const main = mainNetwork(server.engine)
  const [draft, setDraft] = useState<Draft>(() => draftOf(target?.config, main))
  const [section, setSection] = useState<SectionName>('general')
  const [fresh, setFresh] = useState(false)
  const [problems, setProblems] = useState<FieldError[]>([])
  const [failure, setFailure] = useState<{ message: string; detail: string | undefined }>()
  const [busy, setBusy] = useState(false)
  const [pull, setPull] = useState<PullState>()
  const work = useRef<AbortController | undefined>(undefined)
  const body = useRef<HTMLDivElement>(null)
  const ids = useId()
  const toast = useToast()
  const messagesOf = useDomainMessages()
  const [domain, setDomain] = useState(noDomain)
  const [wrongDomain, setWrongDomain] = useState<DomainMessages>({})
  const named = !target && domain.host.trim() !== ''
  const [project, setProject] = useState(asked)
  const chosen = projects?.list.find((item) => String(item.id) === project)
  const prefix = chosen?.prefix ?? ''

  // In a project, a container goes in its network. Another one that the person chose stays.
  const usual = chosen?.network || main
  const lastUsual = useRef(main)
  useEffect(() => {
    const before = lastUsual.current
    lastUsual.current = usual
    if (!target && before !== usual) {
      setDraft((current) => (current.networks.length === 1 && current.networks[0]?.name === before ? { ...current, networks: [{ key: newKey(), name: usual }] } : current))
    }
  }, [usual, target])

  // Closing the form stops the download of the image.
  useEffect(() => () => work.current?.abort(), [])

  // Suggestions. The form works without them.
  const images = useQuery(useCallback(() => call('imagesList'), [call]))
  const volumes = useQuery(useCallback(() => call('volumesList'), [call]))
  const networks = useQuery(useCallback(() => call('networksList'), [call]))
  const ports = useQuery(useCallback(() => call('portsList'), [call]))
  const containers = useQuery(useCallback(() => call('containersList'), [call]))
  const names = useMemo(() => containers.data && new Set(containers.data.map((item) => item.name)), [containers.data])
  const known = useMemo(() => volumes.data && new Set(volumes.data.map((item) => item.name)), [volumes.data])

  // The port of the domain is one that the form opens, or that the image says when the server has it.
  const reference = /[:@][^/]*$/.test(draft.image.trim()) ? draft.image.trim() : `${draft.image.trim()}:latest`
  const local = named && (images.data ?? []).some((image) => image.tags.includes(reference))
  const image = useQuery(useCallback(async () => (local ? call('imagesGet', { path: { id: reference } }) : undefined), [call, local, reference]))
  const opened = draft.ports.filter((row) => row.protocol === 'tcp').flatMap((row) => readPort(row.containerPort) ?? [])
  const exposed = (image.data?.ports ?? []).flatMap((port) => readPort(port.replace(/\/tcp$/, '')) ?? [])
  const domainPort = domain.port ?? likelyPort(opened.length > 0 ? opened : exposed)

  /** Who else uses a port of the server, and the next one that is free. */
  const portNote = (row: PortRow): ReactNode => {
    const port = readPort(row.hostPort)
    const same = (ports.data ?? []).filter((item) => item.protocol === row.protocol && item.container !== target?.name)
    const user = same.find((item) => item.port === port && meets(item.address, row.hostIp))
    if (port === undefined || !user) {
      return undefined
    }
    const free = String(freePort(port, new Set(same.map((item) => item.port))))
    return (
      <span className="text-warn">
        {t('containers.form.ports.used', { name: user.container })}{' '}
        <button
          type="button"
          onClick={(event) => {
            change({ ports: draft.ports.map((other) => (other.key === row.key ? { ...other, hostPort: free } : other)) })
            // This button goes away.
            event.currentTarget.closest('div')?.querySelector('input')?.focus()
          }}
          className="cursor-pointer rounded font-medium text-ink underline underline-offset-2"
        >
          {t('containers.form.ports.use', { port: free })}
        </button>
      </span>
    )
  }

  /** The name that a new volume gets, or who else uses one that exists. */
  const volumeNote = (row: MountRow): ReactNode => {
    const source = row.source.trim()
    if (row.type !== 'volume' || source === '' || target?.config.mounts?.some((mount) => mount.source === source)) {
      return undefined
    }
    const users = volumes.data?.find((item) => item.name === source)?.usedBy ?? []
    if (users.length > 0) {
      return <span className="text-warn">{t('containers.form.mounts.used', { names: users.join(', ') })}</span>
    }
    const name = volumeIn(prefix, source, known)
    return name === source ? undefined : t('containers.form.mounts.named', { name })
  }

  const change = (part: Partial<Draft>) => setDraft((current) => ({ ...current, ...part }))
  const errorOf = (field: string) => {
    const found = problems.find((item) => item.field === field)
    return found && fieldProblem(messageName(field), found.code)
  }

  /** Shows what is wrong, in the part of the form where the first problem is. */
  const showProblems = (found: FieldError[]) => {
    const first = found[0]
    // The page has to show it, with its fields enabled, before the focus goes there.
    flushSync(() => {
      setBusy(false)
      setProblems(found)
      if (first) {
        setSection(sectionOf(first.field))
      }
    })
    lead()
  }

  /** Takes the person to the first field that is wrong. */
  const lead = () => requestAnimationFrame(() => body.current?.querySelector<HTMLElement>('[aria-invalid="true"]')?.focus())

  /** Gives the domain to the container that exists now. Without it, the container still works. */
  const giveDomain = async (container: string) => {
    const fields = fieldsFor({ kind: 'container', container }, domain, domainPort)
    try {
      await call('domainsCreate', { body: fields })
    } catch (error) {
      toast.failure(error, t('domains.notAdded', { name: fields.host }))
    }
  }

  const send = async (config: ContainerConfig): Promise<ContainerChange> =>
    target
      ? // By its name: after a change that failed, the page can still have the identifier of the container that is gone.
        call('containersUpdate', { path: { id: target.name }, query: { recreate: fresh }, body: config })
      : call('containersCreate', { query: chosen ? { project: chosen.id } : {}, body: config })

  const download = async (image: string, signal: AbortSignal) => {
    setPull({ layers: 0, done: 0, percent: 0 })
    try {
      await pullImage(id, image, signal, setPull)
    } finally {
      setPull(undefined)
    }
  }

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setFailure(undefined)
    const { config, problems: found } = configOf(draft, target?.config)
    // Without a name, the server says it with everything else that is wrong.
    if (!target && prefix !== '' && config.name !== '') {
      config.name = nameIn(prefix, config.name.toLowerCase())
    }
    if (found.length > 0) {
      showProblems(found)
      return
    }
    setProblems([])
    setWrongDomain({})
    setBusy(true)
    const controller = new AbortController()
    work.current = controller
    try {
      if (named) {
        // Before anything else: without its ports, the server creates nothing.
        const wrong = messagesOf(await prepare(call, domain, domainPort))
        if (Object.keys(wrong).length > 0) {
          flushSync(() => {
            setBusy(false)
            setWrongDomain(wrong)
            setSection('general')
          })
          lead()
          return
        }
      }
      if (!target && prefix !== '' && config.mounts?.some((mount) => mount.type === 'volume')) {
        // Somebody can be faster than the list of volumes.
        const existing = known ?? new Set((await call('volumesList')).map((item) => item.name))
        config.mounts = config.mounts.map((mount) => (mount.type === 'volume' ? { ...mount, source: volumeIn(prefix, mount.source ?? '', existing) } : mount))
      }
      if (fresh) {
        await download(config.image, controller.signal)
      }
      let result: ContainerChange
      try {
        result = await send(config)
      } catch (error) {
        if (!(error instanceof ApiError) || !['image.missing', 'image.unsure'].includes(error.code)) {
          throw error
        }
        // The server does not have the image yet, or anybody could have put there
        // the one that it has. Get it, and try again.
        try {
          await download(config.image, controller.signal)
        } catch (failed) {
          // It can be an image that somebody made in the server.
          throw error.code === 'image.unsure' && !controller.signal.aborted ? error : failed
        }
        result = await send(config)
      }
      if (named) {
        await giveDomain(config.name)
      }
      onDone(config.name, result)
    } catch (error) {
      if (controller.signal.aborted) {
        return
      }
      const fields = error instanceof ApiError ? (error.problem?.errors ?? []) : []
      if (fields.length > 0) {
        showProblems(fields)
      } else if (error instanceof ApiError && error.code === 'container.name_taken') {
        containers.reload()
        showProblems([{ field: 'name', code: 'taken' }])
      } else {
        setBusy(false)
        setFailure({ message: problem(error instanceof ApiError ? error.code : 'unknown'), detail: withExitCode(dockerWords(error) ?? '', t) || undefined })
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

  const networkNames = [...new Set([main, ...(networks.data ?? []).map((item) => item.name), ...draft.networks.map((row) => row.name)])].filter(
    (name) => name !== '' && (name !== 'host' || can('host.access') || draft.networks.some((row) => row.name === 'host')),
  )

  const parts: Record<SectionName, ReactNode> = {
    general: (
      <>
        <div className="grid grid-cols-1 items-start gap-4 sm:grid-cols-2">
          {!target && projects && <ProjectPicker projects={projects} value={chosen ? project : ''} onChange={setProject} />}
          <NameField
            label={t('containers.form.name')}
            value={draft.name}
            onChange={(name) => change({ name })}
            prefix={prefix}
            lower={prefix !== ''}
            taken={target ? undefined : names}
            error={errorOf('name')}
            data-autofocus
          />
          <TextField
            label={t('containers.form.image')}
            name="image"
            value={draft.image}
            onChange={(event) => change({ image: event.target.value })}
            error={errorOf('image')}
            list={`${ids}-images`}
            placeholder="nginx:alpine"
            autoComplete="off"
            autoCapitalize="none"
            spellCheck={false}
          />
          {target && (
            <div className="sm:col-span-2">
              <CheckField
                label={t('containers.form.fresh')}
                help={t('containers.form.freshHelp')}
                checked={fresh}
                onChange={(event) => setFresh(event.target.checked)}
              />
            </div>
          )}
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
          {!target && (
            <DomainFields
              draft={domain}
              onChange={(part) => {
                setDomain((current) => ({ ...current, ...part }))
                setWrongDomain({})
              }}
              messages={wrongDomain}
              port={domainPort}
            />
          )}
        </div>
      </>
    ),
    env: (
      <>
        <p className="text-sm text-muted">{t('containers.form.env.help')}</p>
        {pairs('env')}
      </>
    ),
    ports: (
      <>
        <p className="text-sm text-muted">{t(server.rootless ? 'containers.form.ports.helpRootless' : 'containers.form.ports.help')}</p>
        <Rows
          rows={draft.ports}
          onChange={(ports) => change({ ports })}
          create={() => ({ key: newKey(), hostIp: '', hostPort: '', containerPort: '', protocol: 'tcp' as Protocol })}
          add={t('containers.form.ports.add')}
          empty={t('containers.form.ports.empty')}
          remove={t('common.remove')}
          bare="after-first"
        >
          {/* A phone has two lines: the address and the protocol, and then the ports. */}
          {(row, changeRow, index) => (
            <>
              <Cell
                className="flex-1 basis-32 max-sm:basis-[calc(100%-5.5rem)]"
                mono
                bare={index > 0}
                label={t('containers.form.ports.address')}
                placeholder="0.0.0.0"
                value={row.hostIp}
                onChange={(hostIp) => changeRow({ hostIp })}
                error={errorOf(`ports[${index}].hostIp`)}
              />
              <Cell
                className="flex-1 basis-24 max-sm:order-1"
                mono
                bare={index > 0}
                label={t('containers.form.ports.host')}
                placeholder="8080"
                value={row.hostPort}
                onChange={(hostPort) => changeRow({ hostPort })}
                error={errorOf(`ports[${index}].hostPort`)}
                note={portNote(row)}
              />
              <ArrowRightIcon className={cx('my-2.5 size-4 shrink-0 text-faint max-sm:order-1', index === 0 && 'mt-7.5')} />
              <Cell
                className="flex-1 basis-24 max-sm:order-1"
                mono
                bare={index > 0}
                label={t('containers.form.ports.container')}
                placeholder="80"
                value={row.containerPort}
                onChange={(containerPort) => changeRow({ containerPort })}
                error={errorOf(`ports[${index}].containerPort`)}
              />
              <Pick<Protocol>
                className="w-20 sm:w-24"
                bare={index > 0}
                label={t('containers.form.ports.protocol')}
                value={row.protocol}
                onChange={(protocol) => changeRow({ protocol })}
                options={[
                  { value: 'tcp', label: 'TCP' },
                  { value: 'udp', label: 'UDP' },
                  { value: 'sctp', label: 'SCTP' },
                ]}
              />
            </>
          )}
        </Rows>
      </>
    ),
    mounts: (
      <>
        <p className="text-sm text-muted">{t('containers.form.mounts.help')}</p>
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
                  note={volumeNote(row)}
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
              <label className="mt-5 flex h-9 cursor-pointer items-center gap-2 text-sm text-muted">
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
        <p className="text-sm text-muted">{t('containers.form.networks.help')}</p>
        <Rows
          rows={draft.networks}
          onChange={(rows) => change({ networks: rows })}
          create={() => ({ key: newKey(), name: networkNames.find((name) => !draft.networks.some((row) => row.name === name)) ?? main })}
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
                <span className="mt-5 flex h-9 items-center text-sm text-muted">{t('containers.form.networks.main')}</span>
              )}
            </>
          )}
        </Rows>
        {can('resources.write') && (
          <QuickNetwork
            onDone={(name) => {
              networks.reload()
              // The new one takes the place of the one that nobody chose.
              const kept = !target && draft.networks.length === 1 && draft.networks[0]?.name === main ? [] : draft.networks
              change({ networks: [...kept, { key: newKey(), name }] })
            }}
          />
        )}
        {errorOf('networks') && (
          <p role="alert" className="text-sm text-danger">
            {errorOf('networks')}
          </p>
        )}
      </>
    ),
    limits: (
      <>
        <p className="text-sm text-muted">{t('containers.form.limits.help')}</p>
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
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
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2">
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
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <CheckField label={t('containers.form.readOnly')} help={t('containers.form.readOnlyHelp')} checked={draft.readOnlyRootfs} onChange={(event) => change({ readOnlyRootfs: event.target.checked })} />
          <CheckField label={t('containers.form.init')} help={t('containers.form.initHelp')} checked={draft.init} onChange={(event) => change({ init: event.target.checked })} />
          <CheckField label={t('containers.form.tty')} help={t('containers.form.ttyHelp')} checked={draft.tty} onChange={(event) => change({ tty: event.target.checked })} />
          <CheckField label={t('containers.form.interactive')} help={t('containers.form.interactiveHelp')} checked={draft.interactive} onChange={(event) => change({ interactive: event.target.checked })} />
        </div>
        <fieldset className="border-t border-line pt-4">
          <legend className="float-left mb-3 w-full text-sm font-medium text-ink">{t('containers.form.labels.title')}</legend>
          <div className="clear-both">
            {Object.keys(draft.toolLabels).length > 0 && (
              <p className="mb-3 text-sm text-muted">{t('containers.form.labels.tools', { count: Object.keys(draft.toolLabels).length })}</p>
            )}
            {pairs('labels')}
          </div>
        </fieldset>
        {can('host.access') && (
          <fieldset className="border-t border-line pt-4">
            <legend className="float-left w-full text-sm font-medium text-ink">{t('containers.form.host.title')}</legend>
            <p className="clear-both mb-3 text-sm text-muted">{t('containers.form.host.help')}</p>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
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
            <p className="mt-4 mb-2 text-sm font-medium text-ink">{t('containers.form.host.devices')}</p>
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
  if (Object.keys(wrongDomain).length > 0) {
    wrongIn.add('general')
  }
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
                'flex shrink-0 cursor-pointer items-center gap-2 rounded-lg px-3 py-2 text-left text-sm font-medium whitespace-nowrap',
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
        <p className="mr-auto self-center text-sm text-muted">
          {asksForHostAccess(draft) && <span className="text-warn">{t('containers.form.hostWarning')}</span>}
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
