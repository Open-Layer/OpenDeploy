// Server-sent events, as far as the API of the panel uses them: an event is
// a few lines of "field: value", and an empty line ends it.

export interface ServerEvent {
  /** The name of the event. A value of a stream has none. */
  name: string
  data: string
}

/**
 * Returns a function that takes the text of a stream as it arrives, in pieces
 * of any size, and gives each event when it is complete.
 */
export function eventParser(emit: (event: ServerEvent) => void): (chunk: string) => void {
  let rest = ''
  let name = ''
  let data: string[] = []

  const line = (text: string) => {
    if (text === '') {
      if (data.length > 0) {
        emit({ name, data: data.join('\n') })
      }
      name = ''
      data = []
      return
    }
    if (text.startsWith(':')) {
      // A comment. The server sends them to keep the connection open.
      return
    }
    const colon = text.indexOf(':')
    const field = colon === -1 ? text : text.slice(0, colon)
    let value = colon === -1 ? '' : text.slice(colon + 1)
    if (value.startsWith(' ')) {
      value = value.slice(1)
    }
    if (field === 'event') {
      name = value
    } else if (field === 'data') {
      data.push(value)
    }
  }

  return (chunk) => {
    rest += chunk
    for (;;) {
      const end = rest.indexOf('\n')
      if (end === -1) {
        return
      }
      const text = rest.slice(0, end)
      rest = rest.slice(end + 1)
      line(text.endsWith('\r') ? text.slice(0, -1) : text)
    }
  }
}
