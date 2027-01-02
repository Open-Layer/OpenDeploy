import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../../api/client.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { dockerWords } from '../../lib/dockerWords.ts'
import { AlertIcon, CheckIcon, CloseIcon } from '../icons.tsx'

type Tone = 'ok' | 'danger'

interface Toast {
  id: number
  tone: Tone
  message: string
  /** What Docker said, when it explains the message. */
  detail: string | undefined
}

interface ToastApi {
  /** Says that something worked. */
  success: (message: string) => void
  /** Says that something worked to who listens to the page. Who looks at it sees what changed. */
  seen: (message: string) => void
  /** Says that something failed, with the message of the error of the API. What failed goes before it, when the person could think that it was another thing. */
  failure: (error: unknown, what?: string) => void
}

type Show = (tone: Tone, message: string, detail?: string) => void

const ToastContext = createContext<{ show: Show; say: (message: string) => void } | null>(null)

/** How long a notice stays. A person has to be able to read it. */
const lifetime = 6000
const longLifetime = 15_000

/**
 * Short notices about what just happened, in a corner of the page. They go
 * away by themselves, and a screen reader announces them.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const [toasts, setToasts] = useState<Toast[]>([])
  const [said, setSaid] = useState({ id: 0, message: '' })
  const nextId = useRef(1)

  const dismiss = useCallback((id: number) => {
    setToasts((current) => current.filter((toast) => toast.id !== id))
  }, [])

  const show = useCallback<Show>(
    (tone, message, detail) => {
      const id = nextId.current++
      setToasts((current) => [...current.slice(-3), { id, tone, message, detail }])
      setTimeout(() => dismiss(id), detail ? longLifetime : lifetime)
    },
    [dismiss],
  )

  const say = useCallback((message: string) => {
    const id = nextId.current++
    setSaid({ id, message })
    setTimeout(() => setSaid((current) => (current.id === id ? { id, message: '' } : current)), lifetime)
  }, [])
  const api = useMemo(() => ({ show, say }), [show, say])

  return (
    <ToastContext value={api}>
      {children}
      <p role="status" className="sr-only">
        {/* The same words again are another notice. */}
        <span key={said.id}>{said.message}</span>
      </p>
      <div
        role="status"
        aria-live="polite"
        className="pointer-events-none fixed inset-x-4 bottom-4 z-30 flex flex-col items-end gap-2 sm:left-auto sm:w-96"
      >
        {toasts.map((toast) => (
          <div
            key={toast.id}
            className="pointer-events-auto flex w-full items-start gap-3 rounded-xl border border-line bg-surface p-3 pl-3.5 text-sm text-ink shadow-float"
          >
            <span className={cx('mt-0.5', toast.tone === 'ok' ? 'text-ok' : 'text-danger')}>
              {toast.tone === 'ok' ? <CheckIcon className="size-[18px]" /> : <AlertIcon className="size-[18px]" />}
            </span>
            <div className="min-w-0 flex-1 py-0.5">
              <p>{toast.message}</p>
              {toast.detail && <p className="mt-1 font-mono text-xs break-words whitespace-pre-wrap text-muted">{toast.detail}</p>}
            </div>
            <button
              type="button"
              aria-label={t('common.dismiss')}
              onClick={() => dismiss(toast.id)}
              className="flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-faint hover:bg-raised hover:text-ink"
            >
              <CloseIcon className="size-4" />
            </button>
          </div>
        ))}
      </div>
    </ToastContext>
  )
}

export function useToast(): ToastApi {
  const context = useContext(ToastContext)
  // The words of an error are the ones of the page that failed.
  const { problem } = useI18n()
  if (!context) {
    throw new Error('useToast needs a ToastProvider')
  }
  const { show, say } = context
  return useMemo<ToastApi>(
    () => ({
      success: (message) => show('ok', message),
      seen: say,
      failure: (error, what = '') => show('danger', `${what} ${problem(error instanceof ApiError ? error.code : 'unknown')}`.trim(), dockerWords(error)),
    }),
    [show, say, problem],
  )
}
