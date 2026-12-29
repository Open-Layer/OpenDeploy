// The theme of the panel. public/theme.js applies the same rules before the
// page is drawn.

export type ThemeChoice = 'light' | 'dark' | 'system'
export type Theme = 'light' | 'dark'

export const themeChoices: readonly ThemeChoice[] = ['light', 'dark', 'system']

export const themeKey = 'opendeploy.theme'

export function parseThemeChoice(value: string | null): ThemeChoice {
  return value === 'light' || value === 'dark' ? value : 'system'
}

/** The theme that a choice means, given what the system prefers. */
export function resolveTheme(choice: ThemeChoice, systemPrefersDark: boolean): Theme {
  if (choice === 'system') {
    return systemPrefersDark ? 'dark' : 'light'
  }
  return choice
}
