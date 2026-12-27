import { cx } from '../../lib/cx.ts'

/** The initials of a person: of its name, or of its username. */
export function initialsOf(displayName: string, username: string): string {
  const words = displayName.trim().split(/\s+/).filter(Boolean)
  const letters = words.length >= 2 ? [words[0], words.at(-1)] : [words[0] ?? username]
  return letters
    .map((word) => [...(word ?? '')][0] ?? '')
    .join('')
    .toUpperCase()
}

interface AvatarProps {
  displayName: string
  username: string
  className?: string
}

/** A circle with the initials of a user. It is decoration: the name is always next to it. */
export function Avatar({ displayName, username, className }: AvatarProps) {
  return (
    <span
      aria-hidden="true"
      className={cx(
        'flex size-9 shrink-0 items-center justify-center rounded-full bg-accent-soft text-[13px] font-semibold text-accent',
        className,
      )}
    >
      {initialsOf(displayName, username)}
    </span>
  )
}
