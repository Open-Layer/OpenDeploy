import { useCallback, useState } from 'react'
import { useQuery } from '../api/query.ts'
import type { StackCheck, StackRepository, StackSource } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { LinesSkeleton } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { noStackErrors, stackErrors } from '../stacks/problems.ts'
import { acceptance, Approval, needsApproval } from './Approval.tsx'
import { wayKey, waysOf, type Way } from './application.ts'
import { inRepository } from './providers.ts'
import { RepositoryFields, sourceOf, type Found } from './RepositoryFields.tsx'
import { WayField } from './WayField.tsx'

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
  const [chosen, setChosen] = useState<Way>()
  const [errors, setErrors] = useState(noStackErrors)
  const [busy, setBusy] = useState(false)
  /** What the person has to accept before the deployment. */
  const [asked, setAsked] = useState<StackCheck>()
  const now = { file: repository.file, builder: repository.builder }
  const ways = found ? waysOf(found.look, now) : []
  const way = ways.find((one) => wayKey(one) === wayKey(chosen ?? now)) ?? ways.find((one) => wayKey(one) === wayKey(now))

  const texts = source.last
  const update = async (accepted?: StackCheck) => {
    if (!found || !way) {
      return
    }
    const body = { file: way.file === '' ? texts.file : '', variables: texts.variables, repository: { ...sourceOf(found), ...way } }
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
        {found && way && (
          <WayField
            ways={ways}
            value={way}
            onChange={setChosen}
            other={found.look.dockerfile ? undefined : t(repository.file === '' ? 'git.ways.same' : 'git.ways.stack')}
          />
        )}
        {found && found.upload === undefined && <p className="text-sm text-muted">{t('git.repository.changeHelp')}</p>}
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
  const { problem } = useI18n()
  const { call } = useServer()
  const { name } = props
  const source = useQuery(useCallback(() => call('stacksSource', { path: { name } }), [call, name]))
  if (!source.data) {
    return (
      <ModalBody>
        {source.error ? <FormError message={problem(source.error.code)} /> : <LinesSkeleton />}
      </ModalBody>
    )
  }
  return <Form {...props} source={source.data} />
}
