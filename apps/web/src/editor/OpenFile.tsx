import { useRef, type ChangeEvent } from 'react'
import { FileIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatBytes } from '../lib/format.ts'

/** The most that the API accepts for a text. */
const largest = 256 * 1024

interface OpenFileProps {
  onOpen: (text: string) => void
  /** Receives why a file cannot be used. */
  onRefuse: (message: string) => void
}

/** A button that reads a Compose file of the computer of the person. */
export function OpenFile({ onOpen, onRefuse }: OpenFileProps) {
  const { t, locale } = useI18n()
  const chooser = useRef<HTMLInputElement>(null)
  const open = async (event: ChangeEvent<HTMLInputElement>) => {
    const chosen = event.target.files?.[0]
    // So that the same file can be chosen again.
    event.target.value = ''
    if (!chosen) {
      return
    }
    if (chosen.size > largest) {
      onRefuse(t('stacks.form.tooLarge', { size: formatBytes(locale, largest) }))
      return
    }
    try {
      const text = new TextDecoder('utf-8', { fatal: true }).decode(await chosen.arrayBuffer())
      onOpen(text.replaceAll('\r\n', '\n'))
    } catch {
      onRefuse(t('stacks.form.unreadable'))
    }
  }
  return (
    <>
      <Button variant="ghost" size="sm" onClick={() => chooser.current?.click()}>
        <FileIcon className="size-4" />
        {t('stacks.form.open')}
      </Button>
      <input ref={chooser} type="file" accept=".yml,.yaml,application/yaml,text/yaml,text/plain" onChange={(event) => void open(event)} hidden />
    </>
  )
}
