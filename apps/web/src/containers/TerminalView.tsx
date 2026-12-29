import { useState, type FormEvent } from 'react'
import { urlOf } from '../api/client.ts'
import { Button } from '../components/ui/Button.tsx'
import { SelectField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { splitCommand } from '../lib/command.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { TerminalScreen, TerminalStatus, useTerminal } from './Terminal.tsx'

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
  const { t } = useI18n()
  const { id: server } = useServer()
  const [choice, setChoice] = useState<Choice>({ shell: 'auto', command: '', user: '' })
  const [badCommand, setBadCommand] = useState(false)
  const terminal = useTerminal(t('containers.terminal.label', { name }))
  const { state, running } = terminal

  const submit = (event: FormEvent) => {
    event.preventDefault()
    const command = choice.shell === 'auto' ? [] : choice.shell === 'custom' ? splitCommand(choice.command) : [choice.shell]
    const missing = command === undefined || (choice.shell === 'custom' && command.length === 0)
    setBadCommand(missing)
    if (!missing) {
      void terminal.open((size) => urlOf('containersTerminal', { server, id }, { ...size, command, user: choice.user.trim() }))
    }
  }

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
          <Button onClick={terminal.close} className="h-10">
            {t('containers.terminal.disconnect')}
          </Button>
        ) : (
          <Button type="submit" variant="primary" className="h-10">
            {t(state.name === 'closed' ? 'containers.terminal.connect' : 'containers.terminal.again')}
          </Button>
        )}
        <TerminalStatus state={state} />
      </form>
      <TerminalScreen terminal={terminal} help={t('containers.terminal.help')} />
    </div>
  )
}
