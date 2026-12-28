import { TextField } from '../components/ui/Field.tsx'

interface CodeFieldProps {
  label: string
  help?: string
  value: string
  onChange: (value: string) => void
  error: string | undefined
  /** Whether it is always one of the application, which only has digits. */
  digits?: boolean
  autoFocus?: boolean
}

/** A field for a code of the second factor. The browser can fill it from a message or from its own codes. */
export function CodeField({ label, help, value, onChange, error, digits = false, autoFocus = false }: CodeFieldProps) {
  return (
    <TextField
      label={label}
      help={help}
      name="code"
      value={value}
      onChange={(event) => onChange(event.target.value)}
      error={error}
      autoComplete="one-time-code"
      autoCapitalize="none"
      autoCorrect="off"
      spellCheck={false}
      inputMode={digits ? 'numeric' : 'text'}
      className="font-mono tracking-wider"
      autoFocus={autoFocus}
    />
  )
}
