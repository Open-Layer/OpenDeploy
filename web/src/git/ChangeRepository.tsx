import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackCheck, StackRepository, StackSource } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, SelectField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { noStackErrors, stackErrors } from '../stacks/problems.ts'
import { acceptance, Approval, needsApproval } from './Approval.tsx'
import { inRepository } from './providers.ts'
import { RepositoryFields, sourceOf, type Found } from './RepositoryFields.tsx'

/** The file that the panel has, and not one of the repository. */
const ofPanel = ''

interface FormProps {
  name: string
  repository: StackRepository
  source: StackSource
  onClose: () => void
  onDone: () => void
}

function Form({ name, repository, source, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const { call } = useServer()
  const toast = useToast()
  const [found, setFound] = useState<Found>()
  const [file, setFile] = useState(repository.file)
  const [errors, setErrors] = useState(noStackErrors)
  const [busy, setBusy] = useState(false)
  /** What the person has to accept before the deployment. */
  const [asked, setAsked] = useState<StackCheck>()
  // A person can have written the path of another file.
  const files = [...new Set([ofPanel, repository.file, found?.look.compose ?? ''])]

  const texts = source.last
  const update = async (accepted?: StackCheck) => {
    if (!found) {
      return
    }
    const body = { file: file === ofPanel ? texts.file : '', variables: texts.variables, repository: { ...sourceOf(found), file, builder: repository.builder } }
    try {
      await call('stacksUpdate', { path: { name }, body: { ...body, ...(accepted ? acceptance(accepted) : {}) } })
    } catch (error) {
      if (accepted || !needsApproval(error)) {
        throw error
      }
      setAsked(await call('stacksCheck', { body: { ...body, name } }))
      return
    }
    toast.success(t('stacks.form.started', { name }))
    onDone()
    onClose()
  }
  const save = async () => {
    setBusy(true)
    setErrors(noStackErrors)
    try {
      await update()
    } catch (error) {
      setErrors(stackErrors(error, texts, i18n))
    }
    setBusy(false)
  }
  if (asked) {
    return <Approval check={asked} onClose={() => setAsked(undefined)} onAccept={() => update(asked)} />
  }
  const spots = [...errors.file, ...errors.variables]
  return (
    <>
      <ModalBody>
        <FormError
          message={errors.form ?? spots[0]?.message}
          detail={errors.form ? errors.detail : spots.map((spot) => [spot.field, spot.detail].filter(Boolean).join(': ')).join('\n') || undefined}
        />
        <RepositoryFields
          initial={
            inRepository(repository)
              ? { account: repository.account, path: repository.account === 0 ? `${repository.address}/${repository.path}` : repository.path, branch: repository.branch, folder: repository.folder }
              : { folder: repository.folder }
          }
          found={found}
          onFind={setFound}
        />
        {found && files.length > 1 && (
          <SelectField
            label={t('stacks.form.file')}
            value={file}
            onChange={setFile}
            options={files.map((value) => ({ value, label: value === ofPanel ? t('git.repository.ofPanel') : t('git.repository.ofRepository', { file: value }) }))}
          />
        )}
        {found && found.upload === undefined && <p className="text-[13px] text-muted">{t('git.repository.changeHelp')}</p>}
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button variant="primary" disabled={!found || busy} onClick={() => void save()}>
          {t(busy ? 'stacks.form.deploying' : inRepository(repository) ? 'git.repository.submit' : 'git.upload.submit')}
        </Button>
      </ModalFooter>
    </>
  )
}

/** The content of the dialog that gives another repository, branch or folder to a stack. */
export function ChangeRepository(props: Omit<FormProps, 'source'>) {
  const { t, problem } = useI18n()
  const { call } = useServer()
  const { name } = props
  const source = useQuery(useCallback(() => call('stacksSource', { path: { name } }), [call, name]))
  if (!source.data) {
    return (
      <ModalBody>
        {source.error ? <FormError message={problem(source.error.code)} /> : <p className="animate-pulse py-6 text-sm text-muted">{t('common.loading')}</p>}
      </ModalBody>
    )
  }
  return <Form {...props} source={source.data} />
}
