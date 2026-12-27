// What Docker says about the state of a container, in English, as "Up 3
// hours (healthy)" or "Exited (137) 2 days ago".

const units: Record<string, number> = {
  second: 1,
  minute: 60,
  hour: 3600,
  day: 86_400,
  week: 604_800,
  month: 2_592_000,
  year: 31_536_000,
}

/** The time that a container has been running, in seconds and more or less. */
export function uptimeOf(status: string): number | undefined {
  const text = /^Up (.+?)(?: \(.*\))?$/.exec(status)?.[1]
  if (text === undefined) {
    return undefined
  }
  if (text === 'Less than a second') {
    return 0
  }
  const about = /^About an? (minute|hour)$/.exec(text)?.[1]
  if (about !== undefined) {
    return units[about]
  }
  const [, count, unit] = /^(\d+) (second|minute|hour|day|week|month|year)s?$/.exec(text) ?? []
  const size = units[unit ?? '']
  return size === undefined ? undefined : Number(count) * size
}

/** The exit code of a container that stopped. */
export function exitCodeOf(status: string): number | undefined {
  const code = /^(?:Exited|Restarting) \((\d+)\)/.exec(status)?.[1]
  return code === undefined ? undefined : Number(code)
}
