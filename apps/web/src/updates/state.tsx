import { useCallback, useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import { DownloadIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FormError } from '../components/ui/Field.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { PullStatus } from '../containers/PullStatus.tsx'
import { pullImage, type PullState } from '../containers/pull.ts'
import { useRefreshOn } from '../docker/EngineEvents.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { dockerWords } from '../lib/dockerWords.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { oldOf, toDownload, type OldContainer, type Target } from './updates.ts'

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
          <p role="status" className="rounded-lg bg-raised px-4 py-3 text-[13px] text-ink">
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

export interface Updating {
  /** Says whether the image of a container has a newer one. */
  isOld: (container: string) => boolean
  isOldStack: (name: string) => boolean
  /** The action that updates a container, or nothing. */
  ofContainer: (container: string) => Action[]
  ofStack: (name: string) => Action[]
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
