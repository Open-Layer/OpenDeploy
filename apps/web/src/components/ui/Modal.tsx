import { useEffect, useId, useRef, type ReactNode } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { cx } from '../../lib/cx.ts'
import { useServerIfAny } from '../../servers/ServersProvider.tsx'
import { CloseIcon, ServerIcon } from '../icons.tsx'
import { IconButton } from './Button.tsx'

const widths = { md: 'max-w-md', lg: 'max-w-xl', xl: 'max-w-4xl' } as const

interface ModalProps {
  open: boolean
  onClose: () => void
  title: string
  /** How wide it can be. A small one is for a question or a short form. */
  size?: keyof typeof widths
  /** Whether it is about the whole panel, also in the page of a server. */
  ofPanel?: boolean
  children: ReactNode
}

/**
 * A window above the page, for an action or a setting.
 *
 * It is a dialog of the browser: it keeps the focus inside, closes with
 * Escape, and nothing behind it can be used while it is open. Its content
 * only exists while it is open, so a form starts empty each time.
 */
export function Modal({ open, onClose, title, size = 'md', ofPanel = false, children }: ModalProps) {
  const { t } = useI18n()
  const server = useServerIfAny()
  const dialog = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  useEffect(() => {
    const element = dialog.current
    if (!element) {
      return
    }
    if (open && !element.open) {
      element.showModal()
      // The browser puts the focus in the first control, which is the button
      // to close. "data-autofocus" marks a better one.
      element.querySelector<HTMLElement>('[data-autofocus]')?.focus()
    } else if (!open && element.open) {
      element.close()
    }
  }, [open])

  return (
    <dialog
      ref={dialog}
      aria-labelledby={titleId}
      aria-describedby={server?.several && !ofPanel ? `${titleId}-server` : undefined}
      onClose={() => {
        if (open) {
          onClose()
        }
      }}
      onClick={(event) => {
        // A click on the dialog itself is a click on what is behind it.
        if (event.target === dialog.current) {
          onClose()
        }
      }}
      className={cx(
        // The title and the buttons stay in place, and what is between them scrolls.
        'm-auto max-h-[calc(100dvh-2rem)] w-[calc(100vw-2rem)] flex-col overflow-hidden rounded-2xl border border-line bg-surface p-0 text-left text-ink shadow-float backdrop:bg-overlay open:flex',
        '[&>form]:flex [&>form]:min-h-0 [&>form]:flex-col',
        widths[size],
      )}
    >
      {open && (
        <>
          <div className="flex shrink-0 items-start gap-3 px-5 pt-4 pb-1">
            <div className="min-w-0 flex-1 py-1.5">
              <h2 id={titleId} className="text-base font-semibold tracking-tight">
                {title}
              </h2>
              {/* With several servers, nobody changes one in the place of another. */}
              {server?.several && !ofPanel && (
                <p id={`${titleId}-server`} className="mt-0.5 flex items-center gap-1.5 text-sm text-muted">
                  <ServerIcon className="size-4 shrink-0" />
                  <span className="min-w-0 truncate">{t('servers.onServer', { name: server.name })}</span>
                </p>
              )}
            </div>
            <IconButton label={t('common.close')} onClick={onClose} className="-mr-2">
              <CloseIcon />
            </IconButton>
          </div>
          {children}
        </>
      )}
    </dialog>
  )
}

/** The content of a modal, above its buttons. */
export function ModalBody({ children }: { children: ReactNode }) {
  return <div className="flex min-h-0 flex-col gap-4 overflow-y-auto px-5 pt-2 pb-5">{children}</div>
}

/** The buttons of a modal. The main one goes last. */
export function ModalFooter({ children }: { children: ReactNode }) {
  return <div className="flex shrink-0 flex-wrap justify-end gap-2 border-t border-line px-5 py-3.5">{children}</div>
}
