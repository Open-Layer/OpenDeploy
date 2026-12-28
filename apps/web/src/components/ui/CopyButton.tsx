import { useEffect, useState } from 'react'
import { useI18n } from '../../i18n/I18nProvider.tsx'
import { CheckIcon, CopyIcon } from '../icons.tsx'

/** A small button that copies a text, as an identifier. */
export function CopyButton({ text, label }: { text: string; label: string }) {
  const { t } = useI18n()
  const [copied, setCopied] = useState(false)
  useEffect(() => {
    if (!copied) {
      return
    }
    const timer = setTimeout(() => setCopied(false), 2000)
    return () => clearTimeout(timer)
  }, [copied])

  return (
    <button
      type="button"
      aria-label={copied ? t('common.copied') : label}
      title={copied ? t('common.copied') : label}
      onClick={() => {
        void navigator.clipboard.writeText(text).then(
          () => setCopied(true),
          () => undefined,
        )
      }}
      className="inline-flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-md text-faint transition-colors hover:bg-raised hover:text-ink"
    >
      {copied ? <CheckIcon className="size-4 text-ok" /> : <CopyIcon className="size-4" />}
    </button>
  )
}
