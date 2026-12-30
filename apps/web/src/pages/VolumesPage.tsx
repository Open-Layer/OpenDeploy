import { useCallback, useState, type FormEvent } from 'react'
import { useQuery } from '../api/query.ts'
import type { Volume } from '../api/schema.ts'
import { EyeIcon, PlusIcon, ProjectsIcon, TrashIcon, VolumesIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Code, Fact, Facts } from '../components/ui/Facts.tsx'
import { FormError, TextField } from '../components/ui/Field.tsx'
import { Choices, matches, NoMatches, SearchField, Toolbar } from '../components/ui/Filters.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, Notice } from '../components/ui/Notice.tsx'
import { Pairs, ResourceCard, UsedBy } from '../components/ui/Resource.tsx'
import { Cell, Rows } from '../components/ui/Rows.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { newKey, type PairRow } from '../containers/draft.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { useAddressed, useSearch } from '../router/router.tsx'
import { DockerUnavailable } from '../servers/DockerUnavailable.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { VolumeFiles } from '../volumes/VolumeFiles.tsx'

function CreateDialog({ onClose, onDone }: { onClose: () => void; onDone: () => void }) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const toast = useToast()
  const [name, setName] = useState('')
  const [options, setOptions] = useState<PairRow[]>([])
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    const chosen = Object.fromEntries(options.filter((row) => row.name.trim() !== '').map((row) => [row.name.trim(), row.value]))
    try {
      const volume = await call('volumesCreate', { body: { name: name.trim(), options: chosen } })
      toast.success(t('volumes.created', { name: volume.name }))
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
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('volumes.name')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        <details>
          <summary className="cursor-pointer text-sm font-medium text-ink">{t('volumes.options')}</summary>
          <p className="mt-2 mb-3 text-sm text-muted">{t('volumes.optionsHelp')}</p>
          <Rows
            bare
            rows={options}
            onChange={setOptions}
            create={() => ({ key: newKey(), name: '', value: '' })}
            add={t('volumes.addOption')}
            empty={t('volumes.noOptions')}
            remove={t('common.remove')}
          >
            {(row, change) => (
              <>
                <Cell bare mono className="flex-1 basis-28" label={t('containers.form.pair.name')} value={row.name} onChange={(value) => change({ name: value })} error={undefined} />
                <Cell bare mono className="flex-1 basis-40" label={t('containers.form.pair.value')} value={row.value} onChange={(value) => change({ value })} error={undefined} />
              </>
            )}
          </Rows>
        </details>
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('containers.form.creating') : t('volumes.createSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

const filters = ['all', 'used', 'unused'] as const
type Filter = (typeof filters)[number]
type Dialog = { kind: 'create' } | { kind: 'inspect' | 'files' | 'delete'; volume: Volume }

/** The volumes, where the containers keep their data. */
export function VolumesPage() {
  const { t, locale } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  usePageTitle(t('volumes.title'))
  const list = useQuery(
    useCallback(() => call('volumesList'), [call]),
    { refreshMs: 30_000 },
  )
  // Docker measures the volumes each time, so their sizes come later.
  const sizes = useQuery(useCallback(() => call('volumesSizes'), [call]))
  const reload = useCallback(() => {
    list.reload()
    sizes.reload()
  }, [list.reload, sizes.reload])
  useRefreshOn('volume container', reload)
  const [search, setSearch] = useSearch()
  const [filter, setFilter] = useAddressed<Filter>('use', 'all', filters)
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const write = can('resources.write')
  // The panel keeps its own data for itself.
  const explores = (volume: Volume) => can('containers.exec') && !volume.panel && !volume.internal && (!volume.onHost || can('host.access'))

  const all = list.data ?? []
  const found = all.filter((volume) => matches(search, volume.name, volume.stack, ...volume.usedBy))
  const shown = found.filter((volume) => filter === 'all' || volume.usedBy.length > 0 === (filter === 'used'))
  const nameOf = (volume: Volume) => (volume.anonymous ? t('volumes.unnamed', { id: volume.name.slice(0, 12) }) : volume.name)
  const sizeOf = (volume: Volume) => {
    const size = sizes.data?.sizes[volume.name]
    return size === undefined ? (sizes.loading ? t('volumes.measuring') : '—') : formatBytes(locale, size)
  }
  const badges = (volume: Volume) =>
    (volume.panel || volume.onHost || volume.stack !== '') && (
      <>
        {volume.panel && <Badge>{t('volumes.panel')}</Badge>}
        {volume.onHost && <Badge tone="warn">{t('containers.mounts.bind')}</Badge>}
        {volume.stack !== '' && <Badge>{volume.stack}</Badge>}
      </>
    )

  return (
    <>
      <PageHeader
        title={t('volumes.title')}
        subtitle={t('volumes.subtitle')}
        actions={
          write &&
          list.data && (
            <Button variant="primary" onClick={() => setDialog({ kind: 'create' })}>
              <PlusIcon className="size-[18px]" />
              {t('volumes.create')}
            </Button>
          )
        }
      />
      {list.error && !list.data ? (
        <DockerUnavailable code={list.error.code} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<VolumesIcon />} title={t('volumes.empty.title')} body={t('volumes.empty.body')} />
      ) : (
        <>
          <Toolbar>
            <SearchField value={search} onChange={setSearch} label={t('volumes.search')} />
            <Choices<Filter>
              label={t('common.use')}
              value={filter}
              onChange={setFilter}
              options={[
                { value: 'all', label: t('common.all'), count: found.length },
                { value: 'used', label: t('common.inUse'), count: found.filter((volume) => volume.usedBy.length > 0).length },
                { value: 'unused', label: t('common.notInUse'), count: found.filter((volume) => volume.usedBy.length === 0).length },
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
              {shown.map((volume) => {
                const actions: Action[] = [
                  { label: t('common.inspect'), icon: <EyeIcon className="size-4" />, onSelect: () => setDialog({ kind: 'inspect', volume }) },
                ]
                if (explores(volume)) {
                  actions.unshift({ label: t('volumes.files.action'), icon: <ProjectsIcon className="size-4" />, onSelect: () => setDialog({ kind: 'files', volume }) })
                }
                if (write && !volume.panel) {
                  actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', volume }) })
                }
                return (
                  <li key={volume.name}>
                    <ResourceCard
                      name={nameOf(volume)}
                      detail={volume.driver}
                      actions={actions}
                      onOpen={() => setDialog({ kind: explores(volume) ? 'files' : 'inspect', volume })}
                      badges={badges(volume)}
                    >
                      <p className="font-medium text-ink tabular-nums">{sizeOf(volume)}</p>
                      <UsedBy names={volume.usedBy} />
                    </ResourceCard>
                  </li>
                )
              })}
            </ul>
          )}
        </>
      )}

      <Modal
        open={dialog !== undefined}
        onClose={close}
        size={dialog?.kind === 'files' ? 'xl' : dialog?.kind === 'inspect' ? 'lg' : 'md'}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'create'
              ? t('volumes.createTitle')
              : dialog.kind === 'inspect' || dialog.kind === 'files'
                ? nameOf(dialog.volume)
                : t('volumes.delete.title', { name: nameOf(dialog.volume) })
        }
      >
        {dialog?.kind === 'create' && <CreateDialog onClose={close} onDone={reload} />}
        {dialog?.kind === 'files' && <VolumeFiles volume={dialog.volume.name} />}
        {dialog?.kind === 'inspect' && (
          <ModalBody>
            <Facts>
              <Fact label={t('volumes.name')}>
                <Code>{dialog.volume.name}</Code>
              </Fact>
              <Fact label={t('volumes.size')}>{sizeOf(dialog.volume)}</Fact>
              <Fact label={t('volumes.driver')}>{dialog.volume.driver}</Fact>
              <Fact label={t('volumes.mountpoint')}>
                <Code>{dialog.volume.mountpoint || '—'}</Code>
              </Fact>
              <Fact label={t('containers.detail.created')}>{dialog.volume.createdAt ? formatDateTime(locale, dialog.volume.createdAt) : '—'}</Fact>
              <Fact label={t('common.usedByTitle')}>
                <UsedBy names={dialog.volume.usedBy} limit={20} />
              </Fact>
            </Facts>
            <section>
              <h3 className="mb-2 text-sm font-medium text-ink">{t('volumes.options')}</h3>
              <Pairs values={dialog.volume.options} empty={t('volumes.noOptions')} />
            </section>
            <section>
              <h3 className="mb-2 text-sm font-medium text-ink">{t('containers.form.labels.title')}</h3>
              <Pairs values={dialog.volume.labels} empty={t('containers.form.labels.empty')} />
            </section>
          </ModalBody>
        )}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={
              dialog.volume.usedBy.length > 0 ? (
                t('volumes.delete.used', { names: dialog.volume.usedBy.join(', ') })
              ) : (
                <>
                  <p className="font-medium text-danger">{t('volumes.delete.data')}</p>
                  <p className="mt-2">{t('volumes.delete.body')}</p>
                </>
              )
            }
            submit={t('volumes.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('volumesDelete', { path: { name: dialog.volume.name } })
              toast.success(t('volumes.delete.done', { name: nameOf(dialog.volume) }))
              reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
