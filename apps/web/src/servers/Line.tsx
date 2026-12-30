import { CopyButton } from '../components/ui/CopyButton.tsx'

/** A text to copy, as a command or a key. */
export function Line({ text, label }: { text: string; label: string }) {
  return (
    <div className="flex items-start gap-1 rounded-lg border border-line bg-raised py-1.5 pr-1.5 pl-3">
      <code className="min-w-0 flex-1 py-1 font-mono text-xs break-all whitespace-pre-wrap text-ink">{text}</code>
      <CopyButton text={text} label={label} />
    </div>
  )
}
