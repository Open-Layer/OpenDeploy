import { cx } from '../../lib/cx.ts'
import { Link } from '../../router/router.tsx'

interface TabsProps {
  /** What the tabs divide, as "Parts of the container web". */
  label: string
  tabs: readonly { to: string; label: string; current: boolean }[]
}

/** The parts of a page. Each one has its own address. */
export function Tabs({ label, tabs }: TabsProps) {
  return (
    // "relative" and the space below keep the line of the current tab over the one of the bar while it scrolls.
    <nav aria-label={label} className="mb-6 flex gap-1 overflow-x-auto border-b border-line">
      {tabs.map((tab) => (
        <Link
          key={tab.to}
          to={tab.to}
          aria-current={tab.current ? 'page' : undefined}
          className={cx(
            'shrink-0 border-b-2 px-3 py-2.5 text-sm font-medium whitespace-nowrap transition-colors focus-visible:-outline-offset-2',
            tab.current ? 'border-accent text-ink' : 'border-transparent text-muted hover:text-ink',
          )}
        >
          {tab.label}
        </Link>
      ))}
    </nav>
  )
}
