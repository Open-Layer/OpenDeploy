import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import { readPreference, writePreference } from '../lib/storage.ts'
import { parseThemeChoice, resolveTheme, themeKey, type Theme, type ThemeChoice } from './theme.ts'

interface ThemeState {
  /** What the user chose. */
  choice: ThemeChoice
  /** The theme on the screen. */
  theme: Theme
  setChoice: (choice: ThemeChoice) => void
}

const ThemeContext = createContext<ThemeState | null>(null)

const darkQuery = '(prefers-color-scheme: dark)'

export function ThemeProvider({ children }: { children: ReactNode }) {
  const [choice, setChoiceState] = useState<ThemeChoice>(() => parseThemeChoice(readPreference(themeKey)))
  const [systemDark, setSystemDark] = useState(() => matchMedia(darkQuery).matches)

  useEffect(() => {
    const media = matchMedia(darkQuery)
    const listen = (event: MediaQueryListEvent) => setSystemDark(event.matches)
    media.addEventListener('change', listen)
    return () => media.removeEventListener('change', listen)
  }, [])

  const theme = resolveTheme(choice, systemDark)
  useEffect(() => {
    document.documentElement.dataset.theme = theme
  }, [theme])

  const setChoice = useCallback((next: ThemeChoice) => {
    writePreference(themeKey, next)
    setChoiceState(next)
  }, [])

  const state = useMemo(() => ({ choice, theme, setChoice }), [choice, theme, setChoice])
  return <ThemeContext value={state}>{children}</ThemeContext>
}

export function useTheme(): ThemeState {
  const state = useContext(ThemeContext)
  if (!state) {
    throw new Error('useTheme needs a ThemeProvider')
  }
  return state
}
