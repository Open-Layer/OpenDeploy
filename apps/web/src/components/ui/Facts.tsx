import { Children, Fragment, type ReactNode } from 'react'
import { cx } from '../../lib/cx.ts'

/** A list of names and values, as the version of Docker. */
export function Facts({ children }: { children: ReactNode }) {
  return <dl className="flex flex-col gap-2.5">{children}</dl>
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-x-6 gap-y-0.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
      <dt className="text-sm text-muted">{label}</dt>
      <dd className="min-w-0 text-sm break-words text-ink">{children}</dd>
    </div>
  )
}

/** A few short facts next to each other, each one apart. One that is empty takes no place. */
export function FactLine({ children, className }: { children: ReactNode; className?: string }) {
  return (
    <span className={cx('flex flex-wrap gap-x-4 gap-y-0.5', className)}>
      {Children.map(
        children,
        (child) =>
          typeof child !== 'boolean' &&
          child !== null &&
          child !== '' && (
            // The space is for who copies the line, or listens to it.
            <Fragment>
              <span className="min-w-0 wrap-anywhere">{child}</span>{' '}
            </Fragment>
          ),
      )}
    </span>
  )
}

/** A value that a program uses, as a path or a command. */
export function Code({ children }: { children: ReactNode }) {
  return <span className="font-mono text-xs break-all">{children}</span>
}
