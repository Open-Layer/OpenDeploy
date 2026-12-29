import { useState, type FormEvent } from 'react'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { canJoin, type ItemKind } from './projects.ts'
import type { ProjectsState } from './state.tsx'

interface MoveToProjectProps {
  kind: ItemKind
  name: string
  /** The networks of the container. */
  networks?: readonly string[]
  projects: ProjectsState
  onClose: () => void
}

/** Chooses the project of a stack or of a container, or a new one for it. */
export function MoveToProject({ kind, name, networks, projects, onClose }: MoveToProjectProps) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const toast = useToast()
  const current = kind === 'stack' ? projects.ofStack(name) : projects.ofContainer({ name, stack: '' })
  const [chosen, setChosen] = useState(current ? String(current.id) : projects.list.length > 0 ? '' : 'new')
  const [created, setCreated] = useState('')
  const [join, setJoin] = useState(true)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const network = projects.list.find((project) => String(project.id) === chosen)?.network ?? ''
  const joins = chosen === 'new' ? canJoin(networks, 'new') : chosen !== String(current?.id) && canJoin(networks, network)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      if (chosen === '') {
        if (current) {
          await call('projectsRemove', { path: { project: current.id, kind, name } })
          toast.success(t('projects.move.out', { name, project: current.name }))
        }
      } else {
        const project = chosen === 'new' ? await call('projectsCreate', { body: { name: created.trim() } }) : undefined
        const moved = await call('projectsAdd', { path: { project: project?.id ?? Number(chosen), kind, name } })
        if (joins && join && moved.network !== '') {
          await call('networksConnect', { path: { id: moved.network }, body: { container: name } })
        }
        toast.success(t('projects.move.done', { name, project: moved.name }))
      }
      projects.reload()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['name'], i18n))
      setBusy(false)
      projects.reload()
    }
  }
  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        <SelectField
          label={t('projects.one')}
          value={chosen}
          onChange={setChosen}
          options={[
            { value: '', label: t('projects.none') },
            ...projects.list.map((project) => ({ value: String(project.id), label: project.name })),
            { value: 'new', label: t('projects.create') },
          ]}
          data-autofocus
        />
        {chosen === 'new' && (
          <TextField label={t('projects.form.name')} name="name" value={created} onChange={(event) => setCreated(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
        )}
        {joins && (
          <CheckField
            label={chosen === 'new' ? t('projects.joinNew') : t('projects.join', { network })}
            help={t('projects.joinHelp')}
            checked={join}
            onChange={(event) => setJoin(event.target.checked)}
          />
        )}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t('common.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}
