import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { ImageUpdate } from '../api/schema.ts'
import { DownloadIcon, RestartIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { FormError } from '../components/ui/Field.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { PullStatus } from '../containers/PullStatus.tsx'
import { pullImage, type PullState } from '../containers/pull.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { dockerWords } from '../lib/dockerWords.ts'
import { formatDateTime } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { knownOf, oldOf, toDownload, type About, type OldContainer, type Target } from './updates.ts'

/** Says that the registry has a newer image. */
export function UpdateBadge() {
  const { t } = useI18n()
  return (
    <Badge tone="info">
      <DownloadIcon className="size-3 shrink-0" />
      {t('updates.available')}
    </Badge>
  )
}

/** Downloads the images of some containers, and creates them again. */
function RenewContainers({ containers, onClose, onDone }: { containers: readonly OldContainer[]; onClose: () => void; onDone: () => void }) {
  const { t, problem } = useI18n()
  const { id, call } = useServer()
  const toast = useToast()
  const [step, setStep] = useState<{ image: string; state: PullState } | { container: string }>()
  const [failure, setFailure] = useState<{ message: string; detail: string | undefined }>()
  const work = useRef<AbortController | undefined>(undefined)
  // Closing the dialog stops the download, and what comes after.
  useEffect(() => () => work.current?.abort(), [])

  const start = async () => {
    const { signal } = (work.current = new AbortController())
    setFailure(undefined)
    try {
      for (const image of toDownload(containers)) {
        setStep({ image, state: { layers: 0, done: 0, percent: 0 } })
        await pullImage(id, image, signal, (state) => setStep({ image, state }))
      }
      for (const container of containers) {
        if (signal.aborted) {
          return
        }
        setStep({ container: container.name })
        await call('containersRenew', { path: { id: container.id } })
      }
      toast.success(t('updates.done', { names: containers.map(({ name }) => name).join(', ') }))
      onDone()
      onClose()
    } catch (error) {
      if (!signal.aborted) {
        setFailure({ message: problem(error instanceof ApiError ? error.code : 'unknown'), detail: dockerWords(error) })
        setStep(undefined)
        onDone()
      }
    }
  }
  return (
    <>
      <ModalBody>
        <FormError message={failure?.message} detail={failure?.detail} />
        <p className="text-sm text-muted">{t('updates.containerBody')}</p>
        <ul className="flex flex-col gap-1 text-sm">
          {containers.map((container) => (
            <li key={container.id} className="min-w-0 wrap-anywhere">
              <span className="font-medium text-ink">{container.name}</span> <span className="font-mono text-xs text-muted">{container.image}</span>
            </li>
          ))}
        </ul>
        {step && 'image' in step && <PullStatus image={step.image} state={step.state} />}
        {step && 'container' in step && (
          <p role="status" className="rounded-lg bg-raised px-4 py-3 text-sm text-ink">
            {t('updates.replacing', { name: step.container })}
          </p>
        )}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={step !== undefined} onClick={() => void start()} data-autofocus>
          {t(step ? 'updates.updating' : 'updates.submit')}
        </Button>
      </ModalFooter>
    </>
  )
}

/** Asks before deploying a stack again with the newest images. */
function RenewStack({ name, onClose }: { name: string; onClose: () => void }) {
  const { t } = useI18n()
  const { call, go } = useServer()
  const toast = useToast()
  return (
    <Confirm
      body={t('updates.stackBody')}
      submit={t('updates.submit')}
      submitting={t('updates.updating')}
      onClose={onClose}
      onConfirm={async () => {
        await call('stacksRenew', { path: { name } })
        toast.success(t('stacks.form.started', { name }))
        go(stackPath(name))
      }}
    />
  )
}

interface CheckProps {
  images: readonly ImageUpdate[]
  about: About
  className?: string | undefined
  onChecked: () => void
}

/** Says when the panel asked for the images of a container or a stack, and asks again. */
function Check({ images, about, className, onChecked }: CheckProps) {
  const { t, locale } = useI18n()
  const { can, call } = useServer()
  const toast = useToast()
  const [checking, setChecking] = useState(false)
  // A screen reader only says the problems that somebody asked for.
  const [asked, setAsked] = useState(false)
  const known = knownOf(images, about)
  if (!known) {
    return null
  }
  const check = async () => {
    setChecking(true)
    setAsked(true)
    try {
      const found = knownOf(await call('updatesCheck', { query: about }), about)
      if (found?.state === 'outdated') {
        toast.success(t('updates.newer'))
      } else if (found?.state === 'current' && found.problems.length === 0) {
        toast.success(t('updates.newest'))
      }
    } catch (error) {
      toast.failure(error)
    }
    onChecked()
    setChecking(false)
  }
  return (
    <div className={cx('flex flex-wrap items-center gap-x-3 gap-y-1 text-sm text-muted', className)}>
      <div className="min-w-0">
        <p>
          {/* A badge next to the name says that there is a newer one, and the problem why it is unknown. */}
          <FactLine>
            {(known.state === 'current' || known.state === 'waiting') && t(`updates.states.${known.state}`)}
            {known.checkedAt && t('updates.checkedAt', { when: formatDateTime(locale, known.checkedAt) })}
          </FactLine>
        </p>
        {known.problems.map(({ image, problem }) => (
          <p key={image} role={asked ? 'alert' : undefined} className="wrap-anywhere">
            {!known.single && <span className="font-mono text-xs">{image}: </span>}
            {t(`updates.problems.${problem}`)}
          </p>
        ))}
      </div>
      {can('resources.write') && (
        <button
          type="button"
          disabled={checking}
          onClick={() => void check()}
          className="inline-flex cursor-pointer items-center gap-1.5 rounded font-medium text-accent hover:underline disabled:cursor-default disabled:no-underline"
        >
          <RestartIcon className={cx('size-3.5', checking && 'animate-spin')} />
          {t(checking ? 'updates.checking' : 'updates.look')}
        </button>
      )}
    </div>
  )
}

export interface Updating {
  /** Says whether the image of a container has a newer one. */
  isOld: (container: string) => boolean
  isOldStack: (name: string) => boolean
  /** The action that updates a container, or nothing. */
  ofContainer: (container: string) => Action[]
  ofStack: (name: string) => Action[]
  /** What says when the images of one were checked, and checks them again. */
  check: (about: About, className?: string) => ReactNode
  open: (target: Target) => void
  /** Says that the dialog is open. */
  asking: boolean
  /** The dialog of the action, which the page has to show. */
  dialog: ReactNode
}

/** What a page needs to say that something is old, and to update it. */
export function useUpdating(onDone: () => void): Updating {
  const { t } = useI18n()
  const { can, call } = useServer()
  const query = useQuery(
    useCallback(async () => {
      const [images, stacks] = await Promise.all([call('updatesList'), call('stacksList')])
      return { images, stacks }
    }, [call]),
    { refreshMs: 60_000 },
  )
  useRefreshOn('container image', query.reload)
  const [target, setTarget] = useState<Target>()
  const close = () => setTarget(undefined)
  const old = useMemo(() => oldOf(query.data?.images ?? [], new Set((query.data?.stacks ?? []).filter((stack) => stack.managed).map((stack) => stack.name))), [query.data])
  const actions = (found: Target | undefined): Action[] =>
    // Whoever cannot read the values cannot deploy a stack.
    found && can('resources.write') && (found.kind === 'containers' || can('secrets.read'))
      ? [{ label: t('updates.submit'), icon: <DownloadIcon className="size-4" />, onSelect: () => setTarget(found) }]
      : []
  const done = () => {
    query.reload()
    onDone()
  }
  return {
    isOld: old.container,
    isOldStack: old.stack,
    ofContainer: (id) => actions(old.targetOf(id)),
    ofStack: (name) => actions(old.targetOfStack(name)),
    check: (about, className) => <Check images={query.data?.images ?? []} about={about} className={className} onChecked={query.reload} />,
    open: setTarget,
    asking: target !== undefined,
    dialog: (
      <Modal open={target !== undefined} onClose={close} title={t('updates.updateTitle', { name: target?.name ?? '' })}>
        {target?.kind === 'stack' && <RenewStack name={target.name} onClose={close} />}
        {target?.kind === 'containers' && <RenewContainers containers={target.containers} onClose={close} onDone={done} />}
      </Modal>
    ),
  }
}
