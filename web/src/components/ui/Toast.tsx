import { createContext, useCallback, useContext, useMemo, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../../api/client.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { AlertIcon, CheckIcon, CloseIcon } from '../icons.tsx'

type Tone = 'ok' | 'danger'

interface Toast {
  id: number
  tone: Tone
  message: string
}

interface ToastApi {
  /** Says that something worked. */
  success: (message: string) => void
  /** Says that something failed, with the message of the error of the API. */
  failure: (error: unknown) => void
}

const ToastContext = createContext<ToastApi | null>(null)

/** How long a notice stays. A person has to be able to read it. */
const lifetime = 6000

/**
 * Short notices about what just happened, in a corner of the page. They go
 * away by themselves, and a screen reader announces them.
 */
export function ToastProvider({ children }: { children: ReactNode }) {
  const { t, problem } = useI18n()
  const [toasts, setToasts] = useState<Toast[]>([])
  const nextId = useRef(1)

  const dismiss = useCallback((id: number) => {
    setToasts((current) => current.filter((toast) => toast.id !== id))
  }, [])

  const show = useCallback(
    (tone: Tone, message: string) => {
      const id = nextId.current++
      setToasts((current) => [...current.slice(-3), { id, tone, message }])
      setTimeout(() => dismiss(id), lifetime)
    },
    [dismiss],
  )

  const api = useMemo<ToastApi>(
    () => ({
      success: (message) => show('ok', message),
      failure: (error) => show('danger', problem(error instanceof ApiError ? error.code : 'unknown')),
    }),
    [show, problem],
  )

  return (
    <ToastContext value={api}>
      {children}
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
            <p className="min-w-0 flex-1 py-0.5">{toast.message}</p>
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
  const api = useContext(ToastContext)
  if (!api) {
    throw new Error('useToast needs a ToastProvider')
  }
  return api
}
