import { useRef, useState, type FormEvent } from 'react'
import type { StackAccess, StackCheck } from '../api/schema.ts'
import { everybody, stackNameFrom } from '../catalog/install.ts'
import { Reach } from '../catalog/Reach.tsx'
import { AlertIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { FormError, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { CodeEditor, type EditorHandle } from '../editor/CodeEditor.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { Access } from '../stacks/Access.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { noStackErrors, stackErrors, stackName, type StackErrors } from '../stacks/problems.ts'
import { linesOf, Spots } from '../stacks/Spots.tsx'
import { acceptance } from './Approval.tsx'
import { composeFor, firstPort, freePort, languageNames, methodsOf, readPort, repositoryName, type Method } from './application.ts'
import type { Taken } from './controls.tsx'
import { RepositoryFields, type Found } from './RepositoryFields.tsx'

/** What a person answers about an application. Without an answer, the panel has one. */
interface Answers {
  method?: Method
  name?: string
  port?: string
  hostPort?: string
  hostIp?: string
}

type Problems = Partial<Record<'port' | 'hostPort' | 'hostIp', string>>

/** Deploys the code of a repository: choosing it is enough, and the rest has an answer. */
export function DeployForm({ taken }: { taken: Taken }) {
  const i18n = useI18n()
  const { t } = i18n
  const { call, go } = useServer()
  const toast = useToast()
  const [found, setFound] = useState<Found>()
  const [answers, setAnswers] = useState<Answers>({})
  const [variables, setVariables] = useState('')
  const [errors, setErrors] = useState<StackErrors>(noStackErrors)
  const [problems, setProblems] = useState<Problems>({})
  const [busy, setBusy] = useState(false)
  /** What the person has to know before the first deployment. */
  const [asked, setAsked] = useState<StackCheck>()
  const form = useRef<HTMLFormElement>(null)
  const editor = useRef<EditorHandle>(null)

  const methods = found ? methodsOf(found.look) : []
  const method = answers.method && methods.includes(answers.method) ? answers.method : methods[0]
  const ownFile = method === 'compose'
  const name = answers.name ?? (found ? stackNameFrom(repositoryName(found.look.repository), taken.names) : '')
  const port = answers.port ?? (found ? String(firstPort(found.look)) : '')
  const opens = port.trim() !== ''
  const hostPort = answers.hostPort ?? String(freePort(readPort(port) ?? 0, new Set(taken.ports.keys())))
  const hostIp = answers.hostIp ?? everybody
  const user = taken.ports.get(Number(hostPort))

  const answer = (part: Answers) => {
    setAnswers((current) => ({ ...current, ...part }))
    setErrors(noStackErrors)
    setProblems({})
  }
  const find = (next: Found | undefined) => {
    setFound(next)
    setErrors(noStackErrors)
    if (next?.path !== found?.path) {
      // The answers were about another application.
      setAnswers({})
      setProblems({})
    }
  }

  /** Takes the person to the first thing that is wrong. */
  const lead = () =>
    requestAnimationFrame(() => {
      const first = form.current?.querySelector<HTMLElement>('[aria-invalid="true"], [role="alert"]')
      first?.focus()
      first?.scrollIntoView({ block: 'center' })
    })

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    const wrongName = name === '' ? 'required' : stackName.test(name) ? undefined : 'invalid_format'
    const wrong: Problems = {}
    if (!ownFile && opens) {
      if (readPort(port) === undefined) {
        wrong.port = i18n.fieldProblem('port', 'invalid_port')
      }
      if (readPort(hostPort) === undefined) {
        wrong.hostPort = i18n.fieldProblem('port', 'invalid_port')
      }
      if (!/^\[?[\da-f.:]+\]?$/i.test(hostIp.trim())) {
        wrong.hostIp = i18n.fieldProblem('hostIp', 'invalid_format')
      }
    }
    setProblems(wrong)
    setErrors({ ...noStackErrors, name: wrongName && i18n.fieldProblem('stackName', wrongName) })
    if (wrongName || Object.keys(wrong).length > 0) {
      lead()
      return
    }
    await deploy(false)
  }

  const deploy = async (accepted: boolean) => {
    if (!found) {
      return
    }
    setBusy(true)
    const file = ownFile ? '' : composeFor({ port: opens ? readPort(port) : undefined, hostPort: readPort(hostPort) ?? 0, hostIp: hostIp.trim() })
    const { account, path, branch, folder, look } = found
    const body = { name, file, variables, repository: { account, path, branch, folder, file: ownFile ? look.compose : '' } }
    try {
      if (!accepted) {
        const check = await call('stacksCheck', { body })
        if (check.access.length > 0 || check.unset.length > 0) {
          setAsked(check)
          setBusy(false)
          return
        }
      }
      await call('stacksCreate', { body: { ...body, ...(asked && ownFile ? acceptance(asked) : {}), pull: (asked?.access.length ?? 0) > 0 } })
      toast.success(t('stacks.form.started', { name }))
      go(stackPath(name, 'deployments'))
    } catch (error) {
      setAsked(undefined)
      setErrors(stackErrors(error, { file, variables }, i18n))
      setBusy(false)
      lead()
    }
  }

  // The person does not see the file here, so what is wrong in it goes above.
  const spots = errors.file
  const access: readonly StackAccess[] = asked?.access ?? []
  const language = found && found.look.language !== '' ? languageNames[found.look.language] : undefined

  return (
    <>
      <form ref={form} onSubmit={(event) => void submit(event)} noValidate className="flex max-w-3xl flex-col gap-5">
        <Card role="group" aria-label={t('git.deploy.repository')}>
          <CardHeader title={t('git.deploy.repository')} />
          <CardBody>
            <RepositoryFields found={found} onFind={find} />
          </CardBody>
        </Card>
        {found && method && (
          <Card role="group" aria-label={t('git.deploy.application')}>
            <CardHeader title={t('git.deploy.application')} />
            <CardBody className="flex flex-col gap-5">
              <FormError
                message={errors.form ?? spots[0]?.message}
                detail={errors.form ? errors.detail : spots.map((spot) => [spot.field, spot.detail].filter(Boolean).join(': ')).join('\n') || undefined}
              />
              {methods.length > 1 ? (
                <SelectField
                  label={t('git.deploy.method')}
                  value={method}
                  onChange={(next) => answer({ method: next })}
                  options={methods.map((value) => ({ value, label: t(`git.deploy.methods.${value}`, { file: found.look.compose }) }))}
                  help={t(`git.deploy.methodHelp.${method}`)}
                />
              ) : (
                <p className="text-[13px] text-muted">
                  <span className="font-medium text-ink">{t(`git.deploy.methods.${method}`, { file: found.look.compose })}</span>
                  {'. '}
                  {t(`git.deploy.methodHelp.${method}`)}
                  {method === 'buildpacks' && language && ` ${t('git.deploy.language', { language })}`}
                </p>
              )}
              {method === 'buildpacks' && !language && (
                <p className="flex items-start gap-2.5 rounded-lg bg-warn-soft px-4 py-3 text-[13px] text-warn">
                  <AlertIcon className="mt-0.5 size-4 shrink-0" />
                  <span>{t('git.deploy.unknown')}</span>
                </p>
              )}
              <TextField
                label={t('catalog.form.name')}
                name="name"
                value={name}
                onChange={(event) => answer({ name: event.target.value })}
                error={errors.name}
                help={t('stacks.form.nameHelp')}
                maxLength={63}
                autoComplete="off"
                autoCapitalize="none"
                spellCheck={false}
              />
              {!ownFile && (
                <>
                  <div className="grid grid-cols-1 gap-5 sm:grid-cols-2">
                    <TextField
                      label={t('git.deploy.port')}
                      name="port"
                      value={port}
                      onChange={(event) => answer({ port: event.target.value })}
                      error={problems.port}
                      help={t('git.deploy.portHelp')}
                      inputMode="numeric"
                      maxLength={5}
                      autoComplete="off"
                    />
                    {opens && (
                      <TextField
                        label={t('git.deploy.hostPort')}
                        name="hostPort"
                        value={hostPort}
                        onChange={(event) => answer({ hostPort: event.target.value })}
                        error={problems.hostPort}
                        help={user ? <span className="text-warn">{t('catalog.answers.used', { name: user })}</span> : t('git.deploy.hostPortHelp')}
                        inputMode="numeric"
                        maxLength={5}
                        autoComplete="off"
                      />
                    )}
                  </div>
                  {opens && <Reach label={t('git.deploy.reach')} help="" value={hostIp} onChange={(next) => answer({ hostIp: next })} error={problems.hostIp} />}
                </>
              )}
              <div className="flex flex-col gap-2">
                <CodeEditor
                  label={t('stacks.form.variables')}
                  language="env"
                  value={variables}
                  onChange={(next) => {
                    setVariables(next)
                    setErrors(noStackErrors)
                  }}
                  marked={linesOf(errors.variables)}
                  invalid={errors.variables.length > 0}
                  describedBy={errors.variables.length > 0 ? 'git-variables' : undefined}
                  className="h-32"
                  placeholder="DATABASE_URL=postgres://…"
                  help={t(ownFile ? 'stacks.form.variablesHelp' : 'git.deploy.variablesHelp')}
                  handle={editor}
                />
                <Spots id="git-variables" spots={errors.variables} editor={editor} />
              </div>
              <div className="flex justify-end border-t border-line pt-4">
                <Button type="submit" variant="primary" disabled={busy}>
                  {t(busy ? 'stacks.form.deploying' : 'stacks.form.deploy')}
                </Button>
              </div>
            </CardBody>
          </Card>
        )}
      </form>
      <Modal open={asked !== undefined} onClose={() => setAsked(undefined)} title={t('stacks.confirm.title', { name })}>
        <ModalBody>
          {access.length > 0 && (
            <>
              <p className="text-sm text-ink">{t('git.deploy.access')}</p>
              <Access access={access} />
            </>
          )}
          {asked && asked.unset.length > 0 && <p className="text-sm break-words text-ink">{t('stacks.confirm.unset', { names: asked.unset.join(', ') })}</p>}
        </ModalBody>
        <ModalFooter>
          <Button onClick={() => setAsked(undefined)} data-autofocus>
            {t('common.cancel')}
          </Button>
          <Button variant={access.length > 0 ? 'danger' : 'primary'} disabled={busy} onClick={() => void deploy(true)}>
            {t(busy ? 'stacks.form.deploying' : access.length > 0 ? 'git.deploy.accessSubmit' : 'stacks.confirm.submit')}
          </Button>
        </ModalFooter>
      </Modal>
    </>
  )
}
