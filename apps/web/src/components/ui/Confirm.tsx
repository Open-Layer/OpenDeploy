import { useEffect, useRef, useState, type ReactNode } from 'react'
import { ApiError } from '../../api/client.ts'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../../lib/formErrors.ts'
import { Button } from './Button.tsx'
import { FormError } from './Field.tsx'
import { ModalBody, ModalFooter } from './Modal.tsx'

interface ConfirmProps {
  body: ReactNode
  /** The text of the button, as "Delete the volume". */
  submit: string
  /** Without it, the button has the color of what cannot be undone. */
  safe?: boolean
  /** What the button says while it works. */
  submitting: string
  onClose: () => void
  /** Does it. The dialog closes when it ends, and shows the error if it fails. */
  onConfirm: (insists: boolean) => Promise<void>
  /** An error that the person can go over, with what happens then. */
  insist?: { code: string; body: string; submit: string }
  /** More choices, between the text and the buttons. */
  children?: ReactNode
}

/** The content of a dialog that asks before something that cannot be undone, or that changes a whole server. */
export function Confirm({ body, submit, safe = false, submitting, onClose, onConfirm, insist, children }: ConfirmProps) {
  const i18n = useI18n()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const [insists, setInsists] = useState(false)
  const cancel = useRef<HTMLButtonElement>(null)

  // A dialog that waits for something before it asks opened without this
  // button, so it could not put the focus here.
  useEffect(() => cancel.current?.focus(), [])

  const confirm = async () => {
    setBusy(true)
    setErrors(noErrors)
    try {
      await onConfirm(insists)
      onClose()
    } catch (error) {
      setErrors(formErrors(error, [], i18n))
      setInsists(insist !== undefined && error instanceof ApiError && error.code === insist.code)
      setBusy(false)
    }
  }

  return (
    <>
      <ModalBody>
        <div className="text-sm text-muted">{body}</div>
        <FormError message={errors.form} detail={errors.detail} />
        {insists && !busy && <p className="text-sm text-muted">{insist?.body}</p>}
        {children}
      </ModalBody>
      <ModalFooter>
        <Button ref={cancel} onClick={onClose} data-autofocus>
          {i18n.t('common.cancel')}
        </Button>
        <Button variant={safe ? 'primary' : 'danger'} onClick={confirm} disabled={busy}>
          {busy ? submitting : insists && insist ? insist.submit : submit}
        </Button>
      </ModalFooter>
    </>
  )
}
