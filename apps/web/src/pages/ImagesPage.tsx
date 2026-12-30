import { useCallback, useEffect, useRef, useState, type FormEvent, type ReactNode } from 'react'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ImageSummary } from '../api/schema.ts'
import { DownloadIcon, EyeIcon, ImagesIcon, TagIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CopyButton } from '../components/ui/CopyButton.tsx'
import { Code, Fact, FactLine, Facts } from '../components/ui/Facts.tsx'
import { FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LinesSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { hiddenValue, Pairs, ResourceCard, UsedBy } from '../components/ui/Resource.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { PullStatus } from '../containers/PullStatus.tsx'
import { pullImage, type PullState } from '../containers/pull.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { joinCommand } from '../lib/command.ts'
import { dockerWords } from '../lib/dockerWords.ts'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { UpdateBadge } from '../updates/state.tsx'
import { UpdatesView } from '../updates/UpdatesView.tsx'

export const imagesPath = '/images'
export const updatesPath = '/images/updates'

/** The start of an identifier, without the name of its algorithm. */
function shortId(id: string): string {
  return id.replace(/^sha256:/, '').slice(0, 12)
}

function PullDialog({ of = '', onClose, onDone }: { of?: string | undefined; onClose: () => void; onDone: () => void }) {
  const { t, problem } = useI18n()
  const { id } = useServer()
  const toast = useToast()
  const [image, setImage] = useState(of)
  const [progress, setProgress] = useState<PullState>()
  const [failure, setFailure] = useState<{ message: string; detail: string | undefined }>()
  const work = useRef<AbortController | undefined>(undefined)
  // Closing the dialog stops the download.
  useEffect(() => () => work.current?.abort(), [])

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const name = image.trim()
    if (name === '') {
      return
    }
    const controller = new AbortController()
    work.current = controller
    setFailure(undefined)
    setProgress({ layers: 0, done: 0, percent: 0 })
    try {
      await pullImage(id, name, controller.signal, setProgress)
      toast.success(t('images.pulled', { image: name }))
      onDone()
      onClose()
    } catch (error) {
      if (!controller.signal.aborted) {
        setFailure({ message: problem(error instanceof ApiError ? error.code : 'unknown'), detail: dockerWords(error) })
        setProgress(undefined)
      }
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={failure?.message} detail={failure?.detail} />
        <TextField
          label={t('images.name')}
          name="image"
          value={image}
          onChange={(event) => setImage(event.target.value)}
          help={t('images.pullHelp')}
          placeholder="postgres:18-alpine"
          disabled={progress !== undefined}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        {progress && <PullStatus image={image.trim()} state={progress} />}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={progress !== undefined || image.trim() === ''}>
          {t('images.pullSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function TagDialog({ image, onClose, onDone }: { image: ImageSummary; onClose: () => void; onDone: () => void }) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const toast = useToast()
  const [name, setName] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('imagesTag', { path: { id: image.id }, body: { name: name.trim() } })
      toast.success(t('images.tagged', { name: name.trim() }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['name'], i18n))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <p className="text-sm text-muted">{t('images.tagBody')}</p>
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('images.newName')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          placeholder="registry.example.com/team/web:1.2"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy || name.trim() === ''}>
          {busy ? t('common.saving') : t('images.tagSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function DeleteDialog({ image, onClose, onDone }: { image: ImageSummary; onClose: () => void; onDone: () => void }) {
  const { t } = useI18n()
  const { call } = useServer()
  const toast = useToast()
  // With several names, a person can take one away and keep the image.
  const [target, setTarget] = useState(image.tags.length > 1 ? (image.tags[0] ?? '') : '')
  const several = image.tags.length > 1
  return (
    <Confirm
      body={t(image.usedBy.length > 0 ? 'images.delete.used' : 'images.delete.body', { names: image.usedBy.join(', ') })}
      submit={t(target === '' ? 'images.delete.submit' : 'images.delete.submitName')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async () => {
        const removal = await call('imagesDelete', { path: { id: target || image.id }, query: { force: target === '' && several } })
        toast.success(t(removal.deleted ? 'images.delete.done' : 'images.delete.untagged', { name: target || image.tags[0] || shortId(image.id) }))
        onDone()
      }}
    >
      {several && (
        <SelectField
          label={t('images.delete.what')}
          value={target}
          onChange={setTarget}
          options={[
            ...image.tags.map((tag) => ({ value: tag, label: t('images.delete.onlyName', { name: tag }) })),
            { value: '', label: t('images.delete.everything', { count: image.tags.length }) },
          ]}
        />
      )}
    </Confirm>
  )
}

function Part({ title, children }: { title: string; children: ReactNode }) {
  return (
    <section>
      <h3 className="mb-2 text-sm font-medium text-ink">{title}</h3>
      {children}
    </section>
  )
}

function InspectDialog({ id }: { id: string }) {
  const { t, locale } = useI18n()
  const { can, call } = useServer()
  const query = useQuery(useCallback(() => call('imagesGet', { path: { id } }), [call, id]))
  const image = query.data
  if (!image) {
    return (
      <ModalBody>
        {query.error ? <LoadError plain error={query.error} onRetry={query.reload} /> : <LinesSkeleton />}
      </ModalBody>
    )
  }
  const list = (values: readonly string[]) => (values.length > 0 ? <Code>{values.join(', ')}</Code> : '—')
  const words = (command: readonly string[]) => (!can('secrets.read') ? hiddenValue : command.length > 0 ? <Code>{joinCommand(command)}</Code> : '—')
  return (
    <ModalBody>
      <Facts>
        <Fact label={t('containers.detail.id')}>
          <span className="flex items-center gap-1">
            <Code>{shortId(image.id)}</Code>
            <CopyButton text={image.id} label={t('containers.detail.copyId')} />
          </span>
        </Fact>
        <Fact label={t('images.names')}>{list(image.tags)}</Fact>
        <Fact label={t('images.size')}>{formatBytes(locale, image.size)}</Fact>
        <Fact label={t('containers.detail.created')}>{formatDateTime(locale, image.createdAt)}</Fact>
        <Fact label={t('images.platform')}>{image.platform || '—'}</Fact>
        <Fact label={t('containers.form.entrypoint')}>{words(image.entrypoint)}</Fact>
        <Fact label={t('containers.form.command')}>{words(image.command)}</Fact>
        <Fact label={t('containers.form.workingDir')}>{image.workingDir ? <Code>{image.workingDir}</Code> : '—'}</Fact>
        <Fact label={t('containers.form.user')}>{image.user || '—'}</Fact>
        <Fact label={t('images.ports')}>{list(image.ports)}</Fact>
        <Fact label={t('images.volumes')}>{list(image.volumes)}</Fact>
        <Fact label={t('common.usedByTitle')}>
          <UsedBy names={image.usedBy} limit={20} />
        </Fact>
      </Facts>
      <Part title={t('containers.detail.env')}>
        <Pairs values={Object.fromEntries(image.env.map((item) => [item.name, item.value ?? hiddenValue]))} empty={t('images.noEnv')} />
      </Part>
      <Part title={t('containers.form.labels.title')}>
        <Pairs values={image.labels} empty={t('containers.form.labels.empty')} />
      </Part>
      {can('secrets.read') && (
        <Part title={t('images.layers', { count: image.layers.length })}>
          <ol className="divide-y divide-line">
            {image.layers.map((layer, index) => (
              <li key={index} className="flex items-baseline justify-between gap-4 py-1.5 font-mono text-xs">
                <span className="min-w-0 break-all text-ink">{layer.command}</span>
                <span className="shrink-0 text-muted tabular-nums">{formatBytes(locale, layer.size)}</span>
              </li>
            ))}
          </ol>
        </Part>
      )}
    </ModalBody>
  )
}

/** The names of an image that say something to a person: the ones with its digest only count when there is no other. */
function namesOf(tags: readonly string[]): readonly string[] {
  const short = tags.filter((tag) => !tag.includes('@'))
  return short.length > 0 ? short : tags
}

/** Says whether the date of an image is the one when somebody built it. Some tools write one of the seventies, so two builds are the same. */
function isDated(date: string): boolean {
  return new Date(date).getUTCFullYear() >= 2000
}

const filters = ['all', 'used', 'unused'] as const
type Filter = (typeof filters)[number]
type Dialog = { kind: 'pull'; of?: string } | { kind: 'inspect' | 'tag' | 'delete'; image: ImageSummary }

/** The images that Docker has. */
export function ImagesPage({ tab }: { tab?: 'updates' }) {
  const { t, locale } = useI18n()
  const { can, call, to } = useServer()
  usePageTitle(t(tab ? 'updates.title' : 'images.title'))
  const list = useQuery(
    useCallback(() => call('imagesList'), [call]),
    { refreshMs: 30_000 },
  )
  useRefreshOn('image container', list.reload)
  const updates = useQuery(
    useCallback(() => call('updatesList'), [call]),
    { refreshMs: 60_000 },
  )
  const old = new Set((updates.data ?? []).filter((image) => image.state === 'outdated' && !image.downloaded).map((image) => image.image))
  const [search, setSearch] = useSearch()
  const [filter, setFilter] = useAddressed<Filter>('use', 'all', filters)
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const write = can('resources.write')

  const all = list.data ?? []
  const found = all.filter((image) => matches(search, ...image.tags, shortId(image.id)))
  const shown = found.filter((image) => filter === 'all' || image.usedBy.length > 0 === (filter === 'used'))
  const nameOf = (image: ImageSummary) => namesOf(image.tags)[0] ?? t('images.unnamed', { id: shortId(image.id) })

  const titles = {
    pull: t('images.pullTitle'),
    inspect: dialog && 'image' in dialog ? nameOf(dialog.image) : '',
    tag: dialog && 'image' in dialog ? t('images.tagTitle', { name: nameOf(dialog.image) }) : '',
    delete: dialog && 'image' in dialog ? t('images.delete.title', { name: nameOf(dialog.image) }) : '',
  }

  return (
    <>
      <PageHeader
        title={t('images.title')}
        actions={
          write &&
          list.data && (
            <Button variant="primary" onClick={() => setDialog({ kind: 'pull' })}>
              <DownloadIcon className="size-[18px]" />
              {t('images.pull')}
            </Button>
          )
        }
      />
      <Tabs
        label={t('images.title')}
        tabs={[
          { to: to(imagesPath), label: t('images.title'), current: !tab },
          { to: to(updatesPath), label: t('updates.title'), current: tab === 'updates' },
        ]}
      />
      {tab ? (
        <UpdatesView onPull={(of) => setDialog({ kind: 'pull', of })} />
      ) : list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<ImagesIcon />} title={t('images.empty.title')} body={t('images.empty.body')} />
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('images.search')} />
            <Choices<Filter>
              label={t('common.use')}
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'all', label: t('common.all'), count: found.length },
                { value: 'used', label: t('common.inUse'), count: found.filter((image) => image.usedBy.length > 0).length },
                { value: 'unused', label: t('common.notInUse'), count: found.filter((image) => image.usedBy.length === 0).length },
              ]}
            />
          </Toolbar>
          {shown.length === 0 ? (
            <NoMatches
              onClear={() => {
                setSearch('')
                setFilter('all')
              }}
            />
          ) : (
            <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
              {shown.map((image) => {
                const actions: Action[] = [
                  { label: t('common.inspect'), icon: <EyeIcon className="size-4" />, onSelect: () => setDialog({ kind: 'inspect', image }) },
                ]
                if (write) {
                  actions.push(
                    { label: t('images.tag'), icon: <TagIcon className="size-4" />, onSelect: () => setDialog({ kind: 'tag', image }) },
                    { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', image }) },
                  )
                }
                const names = namesOf(image.tags)
                return (
                  <li key={image.id}>
                    <ResourceCard
                      name={nameOf(image)}
                      detail={<span className="font-mono">{shortId(image.id)}</span>}
                      actions={actions}
                      onOpen={() => setDialog({ kind: 'inspect', image })}
                      badges={
                        image.tags.length === 0 ? (
                          <Badge tone="warn">{t('images.dangling')}</Badge>
                        ) : (
                          (names.length > 1 || image.tags.some((tag) => old.has(tag))) && (
                            <>
                              {names.slice(1, 4).map((tag) => (
                                <Badge key={tag}>
                                  <span className="min-w-0 truncate">{tag}</span>
                                </Badge>
                              ))}
                              {image.tags.some((tag) => old.has(tag)) && <UpdateBadge />}
                            </>
                          )
                        )
                      }
                    >
                      <p className="tabular-nums">
                        <FactLine>
                          <span className="font-medium text-ink">{formatBytes(locale, image.size)}</span>
                          {isDated(image.createdAt) && formatDateTime(locale, image.createdAt)}
                        </FactLine>
                      </p>
                      <UsedBy names={image.usedBy} />
                    </ResourceCard>
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}
      <Modal open={dialog !== undefined} onClose={close} title={dialog ? titles[dialog.kind] : ''} size={dialog?.kind === 'inspect' ? 'lg' : 'md'}>
        {dialog?.kind === 'pull' && <PullDialog of={dialog.of} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'inspect' && <InspectDialog id={dialog.image.id} />}
        {dialog?.kind === 'tag' && <TagDialog image={dialog.image} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'delete' && <DeleteDialog image={dialog.image} onClose={close} onDone={list.reload} />}
      </Modal>
    </>
  )
}
