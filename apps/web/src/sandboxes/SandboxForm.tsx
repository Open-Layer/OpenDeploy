import { useState, type FormEvent } from 'react'
import type { Sandbox, SandboxOptions } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { emptyDraft, newSandbox, otherImage, type SandboxDraft } from './sandboxes.ts'

const fields = ['name', 'template', 'image', 'cpus', 'memory', 'minutes', 'runtime', 'env', 'value', 'port']

/** Opens a sandbox. */
export function SandboxForm({ options, onClose, onDone }: { options: SandboxOptions; onClose: () => void; onDone: (sandbox: Sandbox) => void }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call, can } = useServer()
  const write = can('resources.write')
  const [draft, setDraft] = useState(() => emptyDraft(options.templates[0]?.id ?? otherImage))
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const change = (part: Partial<SandboxDraft>) => setDraft((before) => ({ ...before, ...part }))
  const errorOf = (field: string) => errors.fields[field]

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      onDone(await call('sandboxesOpen', { body: newSandbox(draft) }))
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('sandboxes.form.name')}
          optional
          name="name"
          value={draft.name}
          onChange={(event) => change({ name: event.target.value })}
          error={errorOf('name') && t('sandboxes.form.nameHelp')}
          help={t('sandboxes.form.nameHelp')}
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
          data-autofocus
        />
        <SelectField
          label={t('sandboxes.form.template')}
          name="template"
          value={draft.template}
          onChange={(template) => change({ template })}
          options={[...options.templates.map((one) => ({ value: one.id, label: one.name })), ...(write ? [{ value: otherImage, label: t('sandboxes.form.another') }] : [])]}
          error={errorOf('template')}
        />
        {draft.template === otherImage && (
          <TextField
            label={t('sandboxes.form.image')}
            name="image"
            value={draft.image}
            onChange={(event) => change({ image: event.target.value })}
            error={errorOf('image')}
            help={t('sandboxes.form.imageHelp')}
            placeholder="python:3.14"
            autoCapitalize="none"
            spellCheck={false}
            className="font-mono"
          />
        )}
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-3">
          <TextField label={t('sandboxes.form.cpus')} name="cpus" inputMode="decimal" value={draft.cpus} onChange={(event) => change({ cpus: event.target.value })} error={errorOf('cpus')} />
          <TextField label={t('sandboxes.form.memory')} name="memory" inputMode="numeric" value={draft.memory} onChange={(event) => change({ memory: event.target.value })} error={errorOf('memory')} />
          <TextField label={t('sandboxes.form.minutes')} name="minutes" inputMode="numeric" value={draft.minutes} onChange={(event) => change({ minutes: event.target.value })} error={errorOf('minutes')} />
        </div>
        <SelectField
          label={t('sandboxes.form.network')}
          name="network"
          value={draft.internet ? 'internet' : 'none'}
          onChange={(value) => change({ internet: value === 'internet' })}
          options={[
            { value: 'none', label: t('sandboxes.form.isolated') },
            { value: 'internet', label: t('sandboxes.form.internet') },
          ]}
          help={t(draft.internet ? 'sandboxes.form.internetHelp' : 'sandboxes.form.isolatedHelp')}
        />
        {draft.internet && write && (
          <>
            <TextField
              label={t('sandboxes.form.port')}
              optional
              name="port"
              inputMode="numeric"
              value={draft.port}
              onChange={(event) => change({ port: event.target.value })}
              error={errorOf('port')}
              help={t('sandboxes.form.portHelp')}
              placeholder="3000"
            />
            {draft.port.trim() !== '' && (
              <CheckField label={t('sandboxes.form.public')} help={t('sandboxes.form.publicHelp')} name="public" checked={draft.public} onChange={(event) => change({ public: event.target.checked })} />
            )}
          </>
        )}
        {options.runtimes.length > 0 && (
          <SelectField
            label={t('sandboxes.form.runtime')}
            name="runtime"
            value={draft.runtime}
            onChange={(runtime) => change({ runtime })}
            options={[{ value: '', label: t('sandboxes.form.usualRuntime') }, ...options.runtimes.map((name) => ({ value: name, label: name }))]}
            error={errorOf('runtime')}
            help={t('sandboxes.form.runtimeHelp')}
          />
        )}
        <TextAreaField
          label={t('sandboxes.form.env')}
          optional
          name="env"
          rows={2}
          value={draft.env}
          onChange={(event) => change({ env: event.target.value })}
          error={errorOf('env') ?? errorOf('value')}
          help={t('sandboxes.form.envHelp')}
          placeholder="NAME=value"
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'sandboxes.form.opening' : 'sandboxes.form.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
