// The routes of the interface, without a library. A pattern is a path with
// parameters, as "/containers/:id".

export type RouteParams = Record<string, string>

function segments(path: string): string[] {
  return path.split('/').filter((segment) => segment !== '')
}

/** Returns the parameters of a path that matches a pattern, or null. */
export function matchPath(pattern: string, pathname: string): RouteParams | null {
  const expected = segments(pattern)
  const actual = segments(pathname)
  if (expected.length !== actual.length) {
    return null
  }
  const params: RouteParams = {}
  for (const [index, part] of expected.entries()) {
    const value = actual[index] ?? ''
    if (part.startsWith(':')) {
      try {
        params[part.slice(1)] = decodeURIComponent(value)
      } catch {
        return null
      }
    } else if (part !== value) {
      return null
    }
  }
  return params
}

/** Says whether a path is a section or something inside it. */
export function isWithin(section: string, pathname: string): boolean {
  const expected = segments(section)
  const actual = segments(pathname)
  if (expected.length === 0) {
    return actual.length === 0
  }
  return expected.every((part, index) => actual[index] === part)
}

/** Builds a path from a pattern and its parameters. */
export function buildPath(pattern: string, params: RouteParams = {}): string {
  const parts = segments(pattern).map((part) => {
    if (!part.startsWith(':')) {
      return part
    }
    const value = params[part.slice(1)]
    if (value === undefined) {
      throw new Error(`the path ${pattern} needs the parameter ${part.slice(1)}`)
    }
    return encodeURIComponent(value)
  })
  return '/' + parts.join('/')
}
