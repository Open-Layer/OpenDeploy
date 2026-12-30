import { useState } from 'react'
import { SelectField, TextField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { everybody, onlyServer } from './install.ts'

/** The answer of a question about who reaches the ports. */
export function Reach({ label, help, value, onChange, error }: { label: string; help: string; value: string; onChange: (value: string) => void; error: string | undefined }) {
  const { t } = useI18n()
  const { server } = useServer()
  const [other, setOther] = useState(value !== everybody && value !== onlyServer)
  const choice = other ? 'other' : value
  return (
    <>
      <SelectField
        label={label}
        value={choice}
        onChange={(next) => {
          setOther(next === 'other')
          onChange(next === 'other' ? '' : next)
        }}
        options={[
          { value: everybody, label: t('stacks.reach.everybody') },
          { value: onlyServer, label: t('stacks.reach.server') },
          { value: 'other', label: t('stacks.reach.choose') },
        ]}
        help={[help, choice === everybody && !server.rootless ? t('stacks.reach.everybodyHelp') : choice === onlyServer ? t('stacks.reach.serverHelp') : ''].filter(Boolean).join(' ')}
      />
      {other && (
        <TextField
          label={t('stacks.reach.address')}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          error={error}
          help={t('stacks.reach.addressHelp')}
          placeholder="192.168.1.10"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
        />
      )}
    </>
  )
}
