import { useEffect, useRef, useState, type RefObject } from 'react'
import type { Problem } from '../api/schema.ts'
import { socketProtocols } from '../api/sessionKey.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import type { Screen } from './terminalScreen.ts'

/** What the server says about the terminal. The rest of the messages is what it shows. */
type Message = { type: 'ready' } | { type: 'exit'; exitCode?: number } | { type: 'problem'; problem: Problem }

export type TerminalState =
  | { name: 'closed' }
  | { name: 'opening' }
  | { name: 'open' }
  /** The command ended, with its code when somebody knows it. */
  | { name: 'ended'; code: number | undefined }
  | { name: 'failed'; code: string }

export interface Terminal {
  state: TerminalState
  running: boolean
  box: RefObject<HTMLDivElement | null>
  /** Opens a terminal. address returns the one of its operation, with the size of the screen. */
  open: (address: (size: { cols: number; rows: number }) => string) => Promise<void>
  /** Ends the terminal that is open, if there is one. */
  close: () => void
}

/** The connection of a terminal, and the screen that shows it. label says to a screen reader what it is about. */
export function useTerminal(label: string): Terminal {
  const [state, setState] = useState<TerminalState>({ name: 'closed' })
  const box = useRef<HTMLDivElement>(null)
  /** Ends the terminal that is open, if there is one. */
  const close = useRef<() => void>(() => undefined)

  // Leaving the page ends the terminal.
  useEffect(() => () => close.current(), [])

  const open: Terminal['open'] = async (addressOf) => {
    close.current()
    setState({ name: 'opening' })
    let ended = false
    let screen: Screen | undefined
    let socket: WebSocket | undefined
    let observer: ResizeObserver | undefined
    close.current = () => {
      ended = true
      observer?.disconnect()
      socket?.close()
      screen?.dispose()
      close.current = () => undefined
    }
    const finish = (next: TerminalState) => {
      if (!ended) {
        ended = true
        observer?.disconnect()
        socket?.close()
        setState(next)
      }
    }

    let openScreen: typeof import('./terminalScreen.ts').openScreen
    try {
      ;({ openScreen } = await import('./terminalScreen.ts'))
    } catch {
      finish({ name: 'failed', code: 'network' })
      return
    }
    // The box has to be on the page before measuring it.
    await new Promise(requestAnimationFrame)
    if (ended || !box.current) {
      return
    }
    box.current.replaceChildren()
    const encoder = new TextEncoder()
    const shown = openScreen(box.current, label, (data) => {
      if (socket?.readyState === WebSocket.OPEN) {
        socket.send(encoder.encode(data))
      }
    })
    screen = shown

    const size = shown.fit()
    const address = new URL(addressOf(size), location.href)
    address.protocol = address.protocol === 'https:' ? 'wss:' : 'ws:'
    socket = new WebSocket(address, socketProtocols())
    socket.binaryType = 'arraybuffer'
    const connection = socket
    connection.onmessage = (event: MessageEvent<ArrayBuffer | string>) => {
      if (typeof event.data !== 'string') {
        shown.write(new Uint8Array(event.data))
        return
      }
      const message = JSON.parse(event.data) as Message
      if (message.type === 'ready') {
        setState({ name: 'open' })
        shown.focus()
      } else if (message.type === 'exit') {
        finish({ name: 'ended', code: message.exitCode })
      } else {
        finish({ name: 'failed', code: message.problem.code })
      }
    }
    // The browser does not say why a connection failed.
    connection.onclose = () => finish({ name: 'failed', code: 'network' })

    let last = size
    observer = new ResizeObserver(() => {
      const next = shown.fit()
      if ((next.cols !== last.cols || next.rows !== last.rows) && connection.readyState === WebSocket.OPEN) {
        last = next
        connection.send(JSON.stringify({ type: 'resize', ...next }))
      }
    })
    observer.observe(box.current)
  }

  return {
    state,
    running: state.name === 'open' || state.name === 'opening',
    box,
    open,
    close: () => {
      close.current()
      setState({ name: 'closed' })
    },
  }
}

/** Says how a terminal is, beside its button. */
export function TerminalStatus({ state }: { state: TerminalState }) {
  const { t } = useI18n()
  return (
    <div role="status" className="flex h-10 items-center">
      {state.name === 'opening' && <Badge dot="pulse">{t('dashboard.stream.connecting')}</Badge>}
      {state.name === 'open' && (
        <Badge tone="ok" dot="pulse">
          {t('containers.terminal.open')}
        </Badge>
      )}
      {state.name === 'ended' && (
        <Badge tone={state.code === 0 ? 'neutral' : 'warn'}>
          {state.code === undefined ? t('containers.terminal.ended') : t('containers.terminal.endedWith', { code: state.code })}
        </Badge>
      )}
    </div>
  )
}

/** The screen of a terminal, or why there is none. */
export function TerminalScreen({ terminal: { state, box }, help }: { terminal: Terminal; help?: string }) {
  const { problem } = useI18n()
  return (
    <>
      {state.name === 'failed' && (
        <div className="mb-4">
          <FormError message={problem(state.code)} />
        </div>
      )}
      <div
        ref={box}
        hidden={state.name === 'closed' || state.name === 'failed'}
        className="h-[60dvh] min-h-72 overflow-hidden rounded-xl border border-line bg-term p-3"
      />
      {state.name === 'closed' && help && <p className="text-sm text-muted">{help}</p>}
    </>
  )
}
