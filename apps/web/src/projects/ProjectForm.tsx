import { useState, type FormEvent } from 'react'
import type { Project } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, TextAreaField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** Creates a project, or changes the name and the description of one. */
export function ProjectForm({ project, onClose, onDone }: { project?: Project; onClose: () => void; onDone: (project: Project) => void }) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const [name, setName] = useState(project?.name ?? '')
  const [description, setDescription] = useState(project?.description ?? '')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    const body = { name: name.trim(), description: description.trim() }
    try {
      onDone(project ? await call('projectsUpdate', { path: { project: project.id }, body }) : await call('projectsCreate', { body }))
    } catch (error) {
      setErrors(formErrors(error, ['name', 'description'], i18n))
      setBusy(false)
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <TextField
          label={t('projects.form.name')}
          name="name"
          value={name}
          onChange={(event) => setName(event.target.value)}
          error={errors.fields.name}
          maxLength={64}
          autoComplete="off"
          data-autofocus
        />
        <TextAreaField
          label={t('projects.form.description')}
          optional
          value={description}
          onChange={(event) => setDescription(event.target.value)}
          error={errors.fields.description}
          maxLength={500}
          rows={3}
        />
        {!project && <p className="text-[13px] text-muted">{t('projects.form.network')}</p>}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t(project ? 'common.save' : 'projects.form.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
