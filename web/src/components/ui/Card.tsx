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
}

export function CardHeader({ title, icon, aside }: CardHeaderProps) {
  return (
    <div className="flex items-center gap-3 px-5 pt-4">
      {icon && <span className="text-faint">{icon}</span>}
      <h2 className="min-w-0 flex-1 truncate text-[13px] font-medium text-muted">{title}</h2>
      {aside}
    </div>
  )
}

export function CardBody({ className, ...props }: HTMLAttributes<HTMLDivElement>) {
  return <div className={cx('px-5 pt-3 pb-5', className)} {...props} />
}
