import { useRef, useState, type ChangeEvent, type DragEvent } from 'react'
import type { UploadedCode } from '../api/schema.ts'
import { UploadIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { cx } from '../lib/cx.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { formatBytes } from '../lib/format.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** The most that the API accepts for the code of an application. */
const largest = 100 * 1024 * 1024

/** A place to leave the file with the code of an application. */
export function UploadField({ onUpload }: { onUpload: (code: UploadedCode, name: string) => void }) {
  const i18n = useI18n()
  const { t, locale } = i18n
  const { call } = useServer()
  const chooser = useRef<HTMLInputElement>(null)
  const [busy, setBusy] = useState<string>()
  const [over, setOver] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const upload = async (file: File | undefined) => {
    if (!file || busy !== undefined) {
      return
    }
    setErrors(noErrors)
    if (file.size > largest) {
      setErrors({ form: t('git.upload.tooLarge', { size: formatBytes(locale, largest) }), fields: {} })
      return
    }
    setBusy(file.name)
    try {
      onUpload(await call('codeUpload', { body: file }), file.name)
    } catch (error) {
      setErrors(formErrors(error, [], i18n))
    }
    setBusy(undefined)
  }
  const choose = (event: ChangeEvent<HTMLInputElement>) => {
    const file = event.target.files?.[0]
    // So that the same file can be chosen again.
    event.target.value = ''
    void upload(file)
  }
  const drag = (event: DragEvent) => {
    event.preventDefault()
    setOver(true)
  }
  const drop = (event: DragEvent) => {
    // The browser would open the file.
    event.preventDefault()
    setOver(false)
    void upload(event.dataTransfer.files[0])
  }
  return (
    <>
      <FormError message={errors.form} detail={errors.detail} />
      <div
        role="group"
        aria-label={t('git.upload.file')}
        onDragEnter={drag}
        onDragOver={drag}
        onDragLeave={() => setOver(false)}
        onDrop={drop}
        className={cx('flex flex-col items-center gap-3 rounded-lg border border-dashed px-4 py-8 text-center', over ? 'border-accent bg-raised' : 'border-line')}
      >
        <UploadIcon className="size-6 text-faint" />
        <p role="status" className="max-w-full text-sm break-words text-ink">
          {busy === undefined ? t('git.upload.drop') : <span className="animate-pulse">{t('git.upload.uploading', { name: busy })}</span>}
        </p>
        <Button variant="primary" disabled={busy !== undefined} onClick={() => chooser.current?.click()}>
          {t('git.upload.choose')}
        </Button>
        <input ref={chooser} type="file" accept=".zip,.tar.gz,.tgz,application/zip,application/gzip" onChange={choose} aria-label={t('git.upload.file')} hidden />
        <p className="text-xs text-muted">{t('git.upload.help', { size: formatBytes(locale, largest) })}</p>
      </div>
    </>
  )
}
