import { createContext, useCallback, useContext, useState, type ReactNode } from 'react'
import type { DomainDraft } from '../domains/names.ts'

/** What a person is writing for a stack. */
export interface StackDraft {
  /** In a project, it is what goes after its prefix. */
  name: string
  /** The identifier of the project of a new stack, or nothing. */
  project?: string
  file: string
  variables: string
  /** When the text that it started from was written. It is empty for a new stack. */
  base: string
  /** The domain that a new stack gets. */
  domain?: DomainDraft
}

const DraftsContext = createContext<Map<string, StackDraft> | null>(null)

/**
 * Keeps what a person writes for the stacks while they look at other pages.
 *
 * It is only in the memory of the page, because it can have passwords: it is
 * gone when the session ends or the page closes.
 */
export function DraftsProvider({ children }: { children: ReactNode }) {
  const [drafts] = useState(() => new Map<string, StackDraft>())
  return <DraftsContext value={drafts}>{children}</DraftsContext>
}

/** The draft of a form. Its key tells the forms apart. */
export function useDraft(key: string, initial: StackDraft) {
  const drafts = useContext(DraftsContext)
  if (!drafts) {
    throw new Error('the drafts of the stacks need a DraftsProvider')
  }
  const [draft, setDraft] = useState(() => drafts.get(key) ?? initial)
  // Whether the form started with what somebody left there before.
  const [restored, setRestored] = useState(() => drafts.has(key))

  const change = useCallback(
    (part: Partial<StackDraft>) =>
      setDraft((current) => {
        const next = { ...current, ...part }
        drafts.set(key, next)
        return next
      }),
    [drafts, key],
  )
  /** Forgets the draft. The form goes back to a text. */
  const reset = useCallback(
    (to?: StackDraft) => {
      drafts.delete(key)
      setRestored(false)
      if (to) {
        setDraft(to)
      }
    },
    [drafts, key],
  )
  return { draft, restored, change, reset }
}
