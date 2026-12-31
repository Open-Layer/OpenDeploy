import type { ComponentProps } from 'react'
import { cx } from '../../lib/cx.ts'

type Variant = 'primary' | 'secondary' | 'ghost' | 'danger'
type Size = 'sm' | 'md'

const base =
  'inline-flex shrink-0 cursor-pointer items-center justify-center gap-2 rounded-lg font-medium whitespace-nowrap transition-colors ' +
  'disabled:pointer-events-none disabled:opacity-50'

const variants: Record<Variant, string> = {
  primary: 'bg-accent text-on-accent hover:bg-accent-strong',
  secondary: 'border border-line bg-surface text-ink hover:bg-raised',
  ghost: 'text-muted hover:bg-raised hover:text-ink',
  danger: 'bg-danger text-on-accent hover:opacity-90',
}

const sizes: Record<Size, string> = {
  sm: 'h-8 px-2.5 text-sm',
  md: 'h-9 px-3.5 text-sm',
}

interface ButtonProps extends ComponentProps<'button'> {
  variant?: Variant
  size?: Size
}

/** The look of a button, for what opens a menu. */
export function buttonStyle(variant: Variant): string {
  return cx(base, variants[variant], sizes.md)
}

export function Button({ variant = 'secondary', size = 'md', type = 'button', className, ...props }: ButtonProps) {
  return <button type={type} className={cx(base, variants[variant], sizes[size], className)} {...props} />
}

interface LinkButtonProps extends Omit<ComponentProps<'a'>, 'target' | 'rel'> {
  variant?: Variant
  size?: Size
}

/** A link to another site or application, with the look of a button. */
export function LinkButton({ variant = 'secondary', size = 'md', className, ...props }: LinkButtonProps) {
  return <a target="_blank" rel="noreferrer" className={cx(base, variants[variant], sizes[size], className)} {...props} />
}

interface IconButtonProps extends Omit<ComponentProps<'button'>, 'aria-label'> {
  /** What the button does. Its icon says nothing to a screen reader. */
  label: string
}

/** A square button that only shows an icon. */
export function IconButton({ label, type = 'button', className, ...props }: IconButtonProps) {
  return (
    <button
      type={type}
      aria-label={label}
      title={label}
      className={cx(base, variants.ghost, 'size-9', className)}
      {...props}
    />
  )
}
