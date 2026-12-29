import { useId, useRef, type KeyboardEvent, type ReactNode, type RefObject } from 'react'
import { cx } from '../../lib/cx.ts'
import { CheckIcon } from '../icons.tsx'
import { IconButton } from './Button.tsx'

// The menus use the popover of the browser, which closes with Escape or with
// a click outside, and stays above everything else. This file places it
// next to its button and moves the focus with the arrows.

interface Popup {
  id: string
  trigger: RefObject<HTMLButtonElement | null>
  list: RefObject<HTMLDivElement | null>
  /** Places the list and focuses an item when it opens. */
  toggled: (open: boolean) => void
  /** Moves the focus with the arrows, Home and End. */
  move: (event: KeyboardEvent<HTMLDivElement>) => void
  /** Closes the list and returns the focus to its button. */
  close: () => void
}

function usePopup(): Popup {
  const id = useId()
  const trigger = useRef<HTMLButtonElement>(null)
  const list = useRef<HTMLDivElement>(null)

  const items = () => [...(list.current?.querySelectorAll<HTMLElement>('[role^="menuitem"]') ?? [])]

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

  return {
    id,
    trigger,
    list,
    toggled: (open) => {
      if (!open) {
        return
      }
      place()
      const all = items()
      ;(all.find((item) => item.getAttribute('aria-checked') === 'true') ?? all[0])?.focus()
    },
    move: (event) => {
      const all = items()
      const current = all.indexOf(document.activeElement as HTMLElement)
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
    },
    close: () => {
      list.current?.hidePopover()
      trigger.current?.focus()
    },
  }
}

const listStyle =
  'fixed inset-auto m-0 max-h-[min(26rem,calc(100dvh-1rem))] max-w-[calc(100vw-1rem)] min-w-44 overflow-y-auto rounded-xl border border-line bg-surface p-1 text-ink shadow-float'
const itemStyle =
  'flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-2.5 py-2 text-left text-sm ' +
  // The mark of the focus goes inside, because the list cuts what is outside.
  'hover:bg-raised focus-visible:bg-raised focus-visible:-outline-offset-2'

interface Option<Value extends string> {
  value: Value
  label: string
  icon?: ReactNode
}

interface ChoiceMenuProps<Value extends string> {
  /** What the menu chooses, as "Theme". */
  label: string
  /** The icon of the button that opens it. */
  icon?: ReactNode
  /** Another button in the place of the one with the icon. */
  button?: { className: string; content: ReactNode }
  options: readonly Option<Value>[]
  value: Value
  onChange: (value: Value) => void
}

/** A button that opens a list to choose one value. */
export function ChoiceMenu<Value extends string>({ label, icon, button, options, value, onChange }: ChoiceMenuProps<Value>) {
  const popup = usePopup()
  return (
    <>
      {button ? (
        <button ref={popup.trigger} type="button" aria-label={label} title={label} popoverTarget={popup.id} aria-haspopup="menu" className={button.className}>
          {button.content}
        </button>
      ) : (
        <IconButton ref={popup.trigger} label={label} popoverTarget={popup.id} aria-haspopup="menu">
          {icon}
        </IconButton>
      )}
      <div
        ref={popup.list}
        id={popup.id}
        popover="auto"
        role="menu"
        aria-label={label}
        onToggle={(event) => popup.toggled(event.newState === 'open')}
        onKeyDown={popup.move}
        className={listStyle}
      >
        {options.map((option) => (
          <button
            key={option.value}
            type="button"
            role="menuitemradio"
            aria-checked={option.value === value}
            onClick={() => {
              onChange(option.value)
              popup.close()
            }}
            className={itemStyle}
          >
            {option.icon && <span className="text-muted">{option.icon}</span>}
            <span className="min-w-0 flex-1 truncate">{option.label}</span>
            {option.value === value && <CheckIcon className="size-4 text-accent" />}
          </button>
        ))}
      </div>
    </>
  )
}

export interface Action {
  label: string
  icon?: ReactNode
  /** An action that deletes or cannot be undone. */
  danger?: boolean
  onSelect: () => void
}

interface ActionMenuProps {
  /** What the actions are for, as "Actions for ana". */
  label: string
  /** The content of the button that opens the menu. */
  children: ReactNode
  actions: readonly Action[]
  /** The style of the button. The default is a square button for an icon. */
  className?: string
}

/** A button that opens a list of actions. */
export function ActionMenu({ label, children, actions, className }: ActionMenuProps) {
  const popup = usePopup()
  return (
    <>
      <button
        ref={popup.trigger}
        type="button"
        aria-label={label}
        title={label}
        aria-haspopup="menu"
        popoverTarget={popup.id}
        className={
          className ??
          'inline-flex size-9 shrink-0 cursor-pointer items-center justify-center rounded-lg text-muted transition-colors hover:bg-raised hover:text-ink'
        }
      >
        {children}
      </button>
      <div
        ref={popup.list}
        id={popup.id}
        popover="auto"
        role="menu"
        aria-label={label}
        onToggle={(event) => popup.toggled(event.newState === 'open')}
        onKeyDown={popup.move}
        className={listStyle}
      >
        {actions.map((action) => (
          <button
            key={action.label}
            type="button"
            role="menuitem"
            onClick={() => {
              popup.close()
              action.onSelect()
            }}
            className={cx(itemStyle, action.danger && 'text-danger')}
          >
            {action.icon && <span className={action.danger ? undefined : 'text-muted'}>{action.icon}</span>}
            <span className="flex-1">{action.label}</span>
          </button>
        ))}
      </div>
    </>
  )
}
