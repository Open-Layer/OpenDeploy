import type { HTMLAttributes, ReactNode } from 'react'
import { cx } from '../../lib/cx.ts'

/** A surface that groups what belongs together: a resource, a figure, a form. */
export function Card({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cx('rounded-xl border border-line bg-surface shadow-card', className)} {...props} />
}

interface CardHeaderProps {
  title: string
  icon?: ReactNode
  /** What goes at the end of the header, as a state or a button. */
  aside?: ReactNode
  /** The level of the heading: 3 for a card of a section that has its own heading. */
  level?: 2 | 3
}

export function CardHeader({ title, icon, aside, level = 2 }: CardHeaderProps) {
  const Heading = level === 2 ? 'h2' : 'h3'
  return (
    <div className="flex items-center gap-3 px-5 pt-4">
      {icon && <span className="text-faint">{icon}</span>}
      <Heading className="min-w-0 flex-1 truncate text-[13px] font-medium text-muted">{title}</Heading>
      {/* A button is taller than the title. It must not make the header taller. */}
      {aside && <div className="-my-2 flex shrink-0 items-center">{aside}</div>}
    </div>
  )
}

/** A card with a title, for a part of the settings. */
export function Section({ title, help, children }: { title: string; help?: string; children: ReactNode }) {
  return (
    <Card className="p-5">
      <h2 className="text-[15px] font-semibold tracking-tight text-ink">{title}</h2>
      {help && <p className="mt-1 text-[13px] text-muted">{help}</p>}
      <div className="mt-4 flex flex-col gap-4">{children}</div>
    </Card>
  )
}

export function CardBody({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cx('px-5 pt-3 pb-5', className)} {...props} />
}
