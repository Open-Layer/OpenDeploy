import { useCallback, useState } from 'react'
import { callFile } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { VolumeEntry } from '../api/schema.ts'
import { AlertIcon, DownloadIcon, FileIcon, LinkIcon, ProjectsIcon } from '../components/icons.tsx'
import { Button, IconButton } from '../components/ui/Button.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { ModalBody } from '../components/ui/Modal.tsx'
import { LinesSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { downloadBlob } from '../lib/download.ts'
import { formatBytes, formatDateTime } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { pathIn, stepsOf } from './paths.ts'

interface Spot {
  path: string
  /** Whether it is a file, and not a folder. */
  file: boolean
}

/** The files of a volume. It only shows them: nobody changes one from here. */
export function VolumeFiles({ volume }: { volume: string }) {
  const [spot, setSpot] = useState<Spot>({ path: '/', file: false })
  const open = (path: string, file = false) => setSpot({ path, file })
  return (
    <ModalBody>
      <Steps path={spot.path} onOpen={open} />
      {spot.file ? <FileView key={spot.path} volume={volume} path={spot.path} /> : <FolderView key={spot.path} volume={volume} path={spot.path} onOpen={open} />}
    </ModalBody>
  )
}

/** Where the person is, with a button for each folder until there. */
function Steps({ path, onOpen }: { path: string; onOpen: (path: string) => void }) {
  const { t } = useI18n()
  const steps = [{ name: t('volumes.files.root'), path: '/' }, ...stepsOf(path)]
  return (
    <nav aria-label={t('volumes.files.where')}>
      <ol className="-mx-1 flex flex-wrap items-center gap-x-1 gap-y-0.5 text-sm">
        {steps.map((step, index) => (
          <li key={step.path} className="flex min-w-0 items-center gap-1">
            {index > 0 && (
              <span aria-hidden="true" className="text-faint">
                /
              </span>
            )}
            {index === steps.length - 1 ? (
              <span aria-current="page" className="rounded px-1 py-0.5 font-medium break-all text-ink">
                {step.name}
              </span>
            ) : (
              <button type="button" onClick={() => onOpen(step.path)} className="cursor-pointer rounded px-1 py-0.5 text-left break-all text-accent hover:underline">
                {step.name}
              </button>
            )}
          </li>
        ))}
      </ol>
    </nav>
  )
}

function Waiting() {
  const { t } = useI18n()
  return (
    <div role="status" className="flex flex-col gap-3">
      <LinesSkeleton />
      <p className="text-sm text-muted">{t('volumes.files.first')}</p>
    </div>
  )
}

const icons = { folder: ProjectsIcon, file: FileIcon, link: LinkIcon, other: FileIcon } as const

function Entry({ entry, onOpen, onDownload }: { entry: VolumeEntry; onOpen: (() => void) | undefined; onDownload: (() => void) | undefined }) {
  const { t, locale } = useI18n()
  const Icon = icons[entry.kind]
  const name = (
    <>
      {entry.name}
      {entry.kind === 'link' && <span className="text-muted"> → {entry.target}</span>}
    </>
  )
  return (
    <li className="flex items-center gap-3 py-1 pr-1.5 pl-3 hover:bg-raised">
      <Icon className={cx('size-[18px] shrink-0', entry.kind === 'folder' ? 'text-accent' : 'text-muted')} />
      {onOpen ? (
        <button type="button" onClick={onOpen} className="min-w-0 flex-1 cursor-pointer rounded py-1.5 text-left text-sm break-all text-ink hover:text-accent">
          {name}
        </button>
      ) : (
        <span className="min-w-0 flex-1 py-1.5 text-sm break-all text-ink">{name}</span>
      )}
      <span className="hidden w-20 shrink-0 text-right text-xs text-muted tabular-nums sm:block">{entry.kind === 'file' && formatBytes(locale, entry.size)}</span>
      <span className="hidden w-40 shrink-0 text-right text-xs text-muted tabular-nums md:block" title={`${entry.mode}, ${entry.user}:${entry.group}`}>
        {formatDateTime(locale, entry.changedAt)}
      </span>
      <span className="size-9 shrink-0">
        {onDownload && (
          <IconButton label={t('volumes.files.downloadName', { name: entry.name })} onClick={onDownload}>
            <DownloadIcon className="size-4" />
          </IconButton>
        )}
      </span>
    </li>
  )
}

/** Gives a file of the volume to the person. */
function useDownload(volume: string) {
  const { id } = useServer()
  const { t } = useI18n()
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const start = async (path: string) => {
    setBusy(true)
    try {
      downloadBlob(path.slice(path.lastIndexOf('/') + 1), await callFile('volumesDownload', { path: { server: id, name: volume }, query: { path } }))
    } catch (error) {
      toast.failure(error)
    }
    setBusy(false)
  }
  return { busy, start: (path: string) => void start(path), label: t(busy ? 'volumes.files.downloading' : 'volumes.files.download') }
}

function FolderView({ volume, path, onOpen }: { volume: string; path: string; onOpen: (path: string, file?: boolean) => void }) {
  const { t } = useI18n()
  const { call } = useServer()
  const download = useDownload(volume)
  const { data, error, reload } = useQuery(useCallback(() => call('volumesFiles', { path: { name: volume }, query: { path } }), [call, volume, path]))
  if (!data) {
    return error ? <LoadError plain error={error} onRetry={reload} /> : <Waiting />
  }
  if (data.entries.length === 0) {
    return <p className="py-6 text-center text-sm text-muted">{t('volumes.files.empty')}</p>
  }
  return (
    <>
      <ul aria-label={t('volumes.files.list')} className="divide-y divide-line overflow-y-auto rounded-lg border border-line">
        {data.entries.map((entry) => {
          const own = pathIn(path, entry.name)
          return (
            <Entry
              key={entry.name}
              entry={entry}
              onOpen={entry.kind === 'folder' ? () => onOpen(own) : entry.kind === 'file' ? () => onOpen(own, true) : undefined}
              onDownload={entry.kind === 'file' && !download.busy ? () => download.start(own) : undefined}
            />
          )
        })}
      </ul>
      {data.more && <p className="text-sm text-muted">{t('volumes.files.more', { count: data.entries.length })}</p>}
    </>
  )
}

function FileView({ volume, path }: { volume: string; path: string }) {
  const { t, locale } = useI18n()
  const { call } = useServer()
  const download = useDownload(volume)
  const { data, error, reload } = useQuery(useCallback(() => call('volumesFile', { path: { name: volume }, query: { path } }), [call, volume, path]))
  if (!data) {
    return error ? <LoadError plain error={error} onRetry={reload} /> : <Waiting />
  }
  return (
    <>
      <div className="flex flex-wrap items-center gap-2">
        <p className="mr-auto text-sm text-muted">
          <FactLine>
            {formatBytes(locale, data.size)}
            {formatDateTime(locale, data.changedAt)}
          </FactLine>
        </p>
        <Button size="sm" disabled={download.busy} onClick={() => download.start(path)}>
          <DownloadIcon className="size-4" />
          {download.label}
        </Button>
      </div>
      {data.binary ? (
        <p className="py-6 text-center text-sm text-muted">{t('volumes.files.binary')}</p>
      ) : data.text === '' ? (
        <p className="py-6 text-center text-sm text-muted">{t('volumes.files.emptyFile')}</p>
      ) : (
        <pre tabIndex={0} aria-label={path} className="max-h-[60vh] overflow-auto rounded-lg border border-line bg-raised p-3 font-mono text-xs leading-5 text-ink">
          {data.text}
        </pre>
      )}
      {data.cut && !data.binary && (
        <p className="flex items-center gap-2 text-sm text-warn">
          <AlertIcon className="size-4 shrink-0" />
          {t('volumes.files.cut')}
        </p>
      )}
    </>
  )
}
