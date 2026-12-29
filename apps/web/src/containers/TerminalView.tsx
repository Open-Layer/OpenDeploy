import { useEffect, useRef, useState, type FormEvent } from 'react'
import { urlOf } from '../api/client.ts'
import type { Problem } from '../api/schema.ts'
import { socketProtocols } from '../api/sessionKey.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { splitCommand } from '../lib/command.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import type { Screen } from './terminalScreen.ts'

/** What the server says about the terminal. The rest of the messages is what it shows. */
type Message = { type: 'ready' } | { type: 'exit'; exitCode?: number } | { type: 'problem'; problem: Problem }

type State =
  | { name: 'closed' }
  | { name: 'opening' }
  | { name: 'open' }
  /** The command ended, with its code when Docker knows it. */
  | { name: 'ended'; code: number | undefined }
  | { name: 'failed'; code: string }

interface Choice {
  shell: 'auto' | '/bin/bash' | '/bin/sh' | 'custom'
  command: string
  user: string
}

interface TerminalViewProps {
  id: string
  name: string
}

/** An interactive terminal inside a container. */
export function TerminalView({ id, name }: TerminalViewProps) {
  const { t, problem } = useI18n()
  const { id: server } = useServer()
  const [choice, setChoice] = useState<Choice>({ shell: 'auto', command: '', user: '' })
  const [state, setState] = useState<State>({ name: 'closed' })
  const [badCommand, setBadCommand] = useState(false)
  const box = useRef<HTMLDivElement>(null)
  /** Ends the terminal that is open, if there is one. */
  const close = useRef<() => void>(() => undefined)

  // Leaving the page ends the terminal.
  useEffect(() => () => close.current(), [])

  const open = async (command: string[]) => {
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
    const finish = (next: State) => {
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
    const shown = openScreen(box.current, t('containers.terminal.label', { name }), (data) => {
      if (socket?.readyState === WebSocket.OPEN) {
        socket.send(encoder.encode(data))
      }
    })
    screen = shown

    const size = shown.fit()
    const address = new URL(urlOf('containersTerminal', { server, id }, { ...size, command, user: choice.user.trim() }), location.href)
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

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const command = choice.shell === 'auto' ? [] : choice.shell === 'custom' ? splitCommand(choice.command) : [choice.shell]
    const missing = command === undefined || (choice.shell === 'custom' && command.length === 0)
    setBadCommand(missing)
    if (!missing) {
      void open(command)
    }
  }

  const running = state.name === 'open' || state.name === 'opening'
  return (
    <div>
      <form onSubmit={submit} className="mb-4 flex flex-wrap items-end gap-3" noValidate>
        <div className="w-full sm:w-44">
          <SelectField<Choice['shell']>
            label={t('containers.terminal.command')}
            value={choice.shell}
            onChange={(shell) => setChoice({ ...choice, shell })}
            disabled={running}
            options={[
              { value: 'auto', label: t('containers.terminal.auto') },
              { value: '/bin/bash', label: '/bin/bash' },
              { value: '/bin/sh', label: '/bin/sh' },
              { value: 'custom', label: t('containers.terminal.custom') },
            ]}
          />
        </div>
        {choice.shell === 'custom' && (
          <div className="w-full sm:w-64">
            <TextField
              label={t('containers.terminal.customCommand')}
              value={choice.command}
              onChange={(event) => setChoice({ ...choice, command: event.target.value })}
              error={badCommand ? t('containers.terminal.badCommand') : undefined}
              placeholder="python3 -i"
              disabled={running}
              spellCheck={false}
              autoCapitalize="none"
              className="font-mono"
            />
          </div>
        )}
        <div className="w-full sm:w-40">
          <TextField
            label={t('containers.terminal.user')}
            optional
            value={choice.user}
            onChange={(event) => setChoice({ ...choice, user: event.target.value })}
            disabled={running}
            spellCheck={false}
            autoCapitalize="none"
          />
        </div>
        {running ? (
          <Button
            onClick={() => {
              close.current()
              setState({ name: 'closed' })
            }}
            className="h-10"
          >
            {t('containers.terminal.disconnect')}
          </Button>
        ) : (
          <Button type="submit" variant="primary" className="h-10">
            {t(state.name === 'closed' ? 'containers.terminal.connect' : 'containers.terminal.again')}
          </Button>
        )}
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
      </form>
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
      {state.name === 'closed' && <p className="text-sm text-muted">{t('containers.terminal.help')}</p>}
    </div>
  )
}
