// The preferences of this browser. A browser can forbid storage, and then
// the panel works with its defaults.

export function readPreference(key: string): string | null {
  try {
    return localStorage.getItem(key)
  } catch {
    return null
  }
}

export function writePreference(key: string, value: string): void {
  try {
    localStorage.setItem(key, value)
  } catch {
    // The preference lasts until the page closes.
  }
}

export function removePreference(key: string): void {
  try {
    localStorage.removeItem(key)
  } catch {
    // There is nothing to remove.
  }
}
