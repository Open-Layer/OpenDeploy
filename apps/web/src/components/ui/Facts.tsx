import type { ReactNode } from 'react'

/** A list of names and values, as the version of Docker. */
export function Facts({ children }: { children: ReactNode }) {
  return <dl className="flex flex-col gap-2.5">{children}</dl>
}

export function Fact({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="grid gap-x-6 gap-y-0.5 sm:grid-cols-[11rem_minmax(0,1fr)]">
      <dt className="text-[13px] text-muted">{label}</dt>
      <dd className="min-w-0 text-sm break-words text-ink">{children}</dd>
    </div>
  )
}

/** A value that a program uses, as a path or a command. */
export function Code({ children }: { children: ReactNode }) {
  return <span className="font-mono text-[13px] break-all">{children}</span>
}
