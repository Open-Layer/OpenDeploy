import { useEffect, useId, useRef, type ReactNode } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { CloseIcon } from '../icons.tsx'
import { IconButton } from './Button.tsx'

interface ModalProps {
  open: boolean
  onClose: () => void
  title: string
  children: ReactNode
}

/**
 * A window above the page, for an action or a setting.
 *
 * It is a dialog of the browser: it keeps the focus inside, closes with
 * Escape, and nothing behind it can be used while it is open. Its content
 * only exists while it is open, so a form starts empty each time.
 */
export function Modal({ open, onClose, title, children }: ModalProps) {
  const { t } = useI18n()
  const dialog = useRef<HTMLDialogElement>(null)
  const titleId = useId()

  useEffect(() => {
    const element = dialog.current
    if (!element) {
      return
    }
    if (open && !element.open) {
      element.showModal()
    } else if (!open && element.open) {
      element.close()
    }
  }, [open])

  return (
    <dialog
      ref={dialog}
      aria-labelledby={titleId}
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
      className="m-auto w-[calc(100vw-2rem)] max-w-md rounded-2xl border border-line bg-surface p-0 text-ink shadow-float backdrop:bg-overlay"
    >
      {open && (
        <>
          <div className="flex items-start gap-3 px-5 pt-4 pb-1">
            <h2 id={titleId} className="min-w-0 flex-1 py-1.5 text-base font-semibold tracking-tight">
              {title}
            </h2>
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
  return <div className="flex flex-col gap-4 px-5 pt-2 pb-5">{children}</div>
}

/** The buttons of a modal. The main one goes last. */
export function ModalFooter({ children }: { children: ReactNode }) {
  return <div className="flex flex-wrap justify-end gap-2 border-t border-line px-5 py-3.5">{children}</div>
}
