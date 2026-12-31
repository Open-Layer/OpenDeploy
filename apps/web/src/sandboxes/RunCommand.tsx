import { useState, type FormEvent } from 'react'
import type { Sandbox, SandboxOutput } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { FactLine } from '../components/ui/Facts.tsx'
import { FormError, TextAreaField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** How long a command of a person can take, in seconds. */
const longest = 300

function Output({ output }: { output: SandboxOutput }) {
  const { t, locale } = useI18n()
  return (
    <section aria-label={t('sandboxes.run.output')} className="flex min-w-0 flex-col gap-2">
      <p className="flex flex-wrap items-center gap-2 text-xs text-muted">
        <Badge tone={output.exitCode === 0 ? 'ok' : 'danger'}>
          {output.timedOut ? t('sandboxes.run.timedOut') : output.exitCode === 0 ? t('sandboxes.run.good') : t('sandboxes.run.exitCode', { code: output.exitCode })}
        </Badge>
        <FactLine>
          {t('sandboxes.run.took', { seconds: new Intl.NumberFormat(locale).format(output.seconds) })}
          {output.cut && t('sandboxes.run.cut')}
        </FactLine>
      </p>
      {[output.stdout, output.stderr].map(
        (text, index) =>
          text !== '' && (
            <pre
              key={index}
              tabIndex={0}
              aria-label={t(index === 0 ? 'sandboxes.run.output' : 'sandboxes.run.errors')}
              className={`max-h-72 overflow-auto rounded-lg border bg-raised p-3 font-mono text-xs leading-5 text-ink ${index === 0 ? 'border-line' : 'border-danger/40'}`}
            >
              {text}
            </pre>
          ),
      )}
      {output.stdout === '' && output.stderr === '' && <p className="text-sm text-muted">{t('sandboxes.run.silent')}</p>}
    </section>
  )
}

/** Runs commands in a sandbox, one after the other. */
export function RunCommand({ sandbox, onClose }: { sandbox: Sandbox; onClose: () => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const [command, setCommand] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const [output, setOutput] = useState<SandboxOutput>()

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    setOutput(undefined)
    try {
      setOutput(await call('sandboxesRun', { path: { name: sandbox.name }, body: { command, seconds: longest } }))
    } catch (error) {
      setErrors(formErrors(error, ['command'], i18n))
    }
    setBusy(false)
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextAreaField
          label={t('sandboxes.run.command')}
          name="command"
          rows={3}
          value={command}
          onChange={(event) => setCommand(event.target.value)}
          error={errors.fields.command}
          help={t('sandboxes.run.help')}
          placeholder="pip install pytest && pytest"
          data-autofocus
        />
        {output && <Output output={output} />}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.close')}</Button>
        <Button type="submit" variant="primary" disabled={busy || command.trim() === ''}>
          {t(busy ? 'sandboxes.run.running' : 'sandboxes.run.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
