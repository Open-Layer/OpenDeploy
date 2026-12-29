import type { StackAccess } from '../api/schema.ts'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { reasonsOf } from './problems.ts'

/** The parts of a file that have access to the server, and why. */
export function Access({ access }: { access: readonly StackAccess[] }) {
  const i18n = useI18n()
  return (
    <ul className="flex flex-col gap-1.5">
      {access.map(({ field, reasons }) => (
        <li key={field} className="text-[13px] text-ink">
          <span className="font-mono text-xs break-all">{field}</span>
          <span className="block break-words text-muted">{reasonsOf(reasons.join(', '), i18n)}</span>
        </li>
      ))}
    </ul>
  )
}
