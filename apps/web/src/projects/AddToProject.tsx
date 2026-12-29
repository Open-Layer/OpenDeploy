import { useState, type FormEvent } from 'react'
import type { Project } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError } from '../components/ui/Field.tsx'
import { matches, SearchField } from '../components/ui/Filters.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServer } from '../servers/ServersProvider.tsx'
import { canJoin, type Item } from './projects.ts'
import type { ProjectsState } from './state.tsx'

interface AddToProjectProps {
  project: Project
  projects: ProjectsState
  /** What the server has, and is not in the project. */
  items: readonly Item[]
  onClose: () => void
  onDone: () => void
}

/** Chooses stacks and containers for a project. */
export function AddToProject({ project, projects, items, onClose, onDone }: AddToProjectProps) {
  const i18n = useI18n()
  const { call } = useServer()
  const { t } = i18n
  const [chosen, setChosen] = useState<readonly Item[]>([])
  const [join, setJoin] = useState(true)
  const [search, setSearch] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)
  const same = (a: Item) => (b: Item) => a.kind === b.kind && a.name === b.name

  const joining = chosen.filter((item) => canJoin(item.networks, project.network))

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      for (const item of chosen) {
        await call('projectsAdd', { path: { project: project.id, kind: item.kind, name: item.name } })
      }
      for (const item of join ? joining : []) {
        await call('networksConnect', { path: { id: project.network }, body: { container: item.name } })
      }
      onDone()
    } catch (error) {
      setErrors(formErrors(error, [], i18n))
      setBusy(false)
      projects.reload()
    }
  }
  if (items.length === 0) {
    return (
      <>
        <ModalBody>
          <p className="text-sm text-muted">{t('projects.add.nothing')}</p>
        </ModalBody>
        <ModalFooter>
          <Button onClick={onClose}>{t('common.close')}</Button>
        </ModalFooter>
      </>
    )
  }
  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {items.length > 8 && <SearchField value={search} onChange={setSearch} label={t('projects.add.search')} />}
        {(['stack', 'container'] as const).map((kind) => {
          const own = items.filter((item) => item.kind === kind && matches(search, item.name))
          return (
            own.length > 0 && (
              <fieldset key={kind} className="flex min-w-0 flex-col gap-3">
                <legend className="mb-3 text-sm font-medium text-ink">{t(kind === 'stack' ? 'nav.stacks' : 'nav.containers')}</legend>
                {own.map((item) => {
                  const other = kind === 'stack' ? projects.ofStack(item.name) : projects.ofContainer({ name: item.name, stack: '' })
                  return (
                    <CheckField
                      key={item.name}
                      label={item.name}
                      help={other && t('projects.add.leaves', { project: other.name })}
                      checked={chosen.some(same(item))}
                      onChange={(event) => setChosen(event.target.checked ? [...chosen, item] : chosen.filter((one) => !same(item)(one)))}
                    />
                  )
                })}
              </fieldset>
            )
          )
        })}
        {joining.length > 0 && <CheckField label={t('projects.join', { network: project.network })} help={t('projects.joinHelp')} checked={join} onChange={(event) => setJoin(event.target.checked)} />}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy || chosen.length === 0}>
          {busy ? t('common.saving') : t('projects.add.submit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
