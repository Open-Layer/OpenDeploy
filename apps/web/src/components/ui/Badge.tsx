import type { ReactNode } from 'react'
import { cx } from '../../lib/cx.ts'

export type Tone = 'neutral' | 'ok' | 'warn' | 'danger' | 'info'

const tones: Record<Tone, string> = {
  neutral: 'bg-raised text-muted',
  ok: 'bg-ok-soft text-ok',
  warn: 'bg-warn-soft text-warn',
  danger: 'bg-danger-soft text-danger',
  info: 'bg-info-soft text-info',
}

interface BadgeProps {
  tone?: Tone
  /** A dot before the text, for a state. It moves while something is in progress. */
  dot?: boolean | 'pulse'
  children: ReactNode
}

/** A short state. The text says it: the color only helps to find it. */
export function Badge({ tone = 'neutral', dot = false, children }: BadgeProps) {
  return (
    <span className={cx('inline-flex max-w-full items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium wrap-anywhere', tones[tone])}>
      {dot && <span className={cx('size-1.5 shrink-0 rounded-full bg-current', dot === 'pulse' && 'animate-pulse')} />}
      {children}
    </span>
  )
}
