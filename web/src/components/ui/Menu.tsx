import { useId, useRef, type KeyboardEvent, type ReactNode } from 'react'
import { cx } from '../../lib/cx.ts'
import { CheckIcon } from '../icons.tsx'
import { IconButton } from './Button.tsx'

interface Option<Value extends string> {
  value: Value
  label: string
  icon?: ReactNode
}

interface ChoiceMenuProps<Value extends string> {
  /** What the menu chooses, as "Theme". */
  label: string
  /** The icon of the button that opens it. */
  icon: ReactNode
  options: readonly Option<Value>[]
  value: Value
  onChange: (value: Value) => void
}

/**
 * A button that opens a list to choose one value.
 *
 * It uses the popover of the browser, which closes with Escape or with a
 * click outside, and stays above everything else. This component places it
 * under its button and moves the focus with the arrows.
 */
export function ChoiceMenu<Value extends string>({ label, icon, options, value, onChange }: ChoiceMenuProps<Value>) {
  const id = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const items = () => [...(list.current?.querySelectorAll<HTMLButtonElement>('[role="menuitemradio"]') ?? [])]

  const place = () => {
    const button = trigger.current
    const popover = list.current
    if (!button || !popover) {
      return
    }
    const anchor = button.getBoundingClientRect()
    const margin = 8
    const left = Math.min(Math.max(margin, anchor.right - popover.offsetWidth), innerWidth - popover.offsetWidth - margin)
    const below = anchor.bottom + 6
    const top = below + popover.offsetHeight > innerHeight - margin ? anchor.top - popover.offsetHeight - 6 : below
    popover.style.left = `${left}px`
    popover.style.top = `${Math.max(margin, top)}px`
  }

  const opened = (open: boolean) => {
    if (!open) {
      return
    }
    place()
    const all = items()
    ;(all.find((item) => item.getAttribute('aria-checked') === 'true') ?? all[0])?.focus()
  }

  const move = (event: KeyboardEvent<HTMLDivElement>) => {
    const all = items()
    const current = all.indexOf(document.activeElement as HTMLButtonElement)
    const target: Record<string, number> = {
      ArrowDown: (current + 1) % all.length,
      ArrowUp: (current - 1 + all.length) % all.length,
      Home: 0,
      End: all.length - 1,
    }
    const next = target[event.key]
    if (next !== undefined) {
      event.preventDefault()
      all[next]?.focus()
    }
  }

  const choose = (next: Value) => {
    onChange(next)
    list.current?.hidePopover()
    trigger.current?.focus()
  }

  return (
    <>
      <IconButton ref={trigger} label={label} popoverTarget={id} aria-haspopup="menu">
        {icon}
      </IconButton>
      <div
        ref={list}
        id={id}
        popover="auto"
        role="menu"
        aria-label={label}
        onToggle={(event) => opened(event.newState === 'open')}
        onKeyDown={move}
        className="fixed inset-auto m-0 min-w-44 rounded-xl border border-line bg-surface p-1 text-ink shadow-float"
      >
        {options.map((option) => (
          <button
            key={option.value}
            type="button"
            role="menuitemradio"
            aria-checked={option.value === value}
            onClick={() => choose(option.value)}
            className={cx(
              'flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-sm',
              'hover:bg-raised focus-visible:bg-raised focus-visible:outline-none',
            )}
          >
            {option.icon && <span className="text-muted">{option.icon}</span>}
            <span className="flex-1">{option.label}</span>
            {option.value === value && <CheckIcon className="size-4 text-accent" />}
          </button>
        ))}
      </div>
    </>
  )
}
