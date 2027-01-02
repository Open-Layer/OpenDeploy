import { useRef, useState, type FormEvent } from 'react'
import { flushSync } from 'react-dom'
import type { StackAccess, StackCheck, StackCheckService } from '../api/schema.ts'
import { everybody, stackNameFrom } from '../stacks/install.ts'
import { Reach } from '../stacks/Reach.tsx'
import { AlertIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { FormError, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { DomainFields, useDomainMessages, type DomainMessages } from '../domains/DomainFields.tsx'
import { prepare } from '../domains/give.ts'
import { fieldsFor, likelyPort, noDomain, serviceFor } from '../domains/names.ts'
import { useServices } from '../domains/useServices.ts'
import type { EditorHandle } from '../editor/CodeEditor.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { nameIn } from '../projects/names.ts'
import { NameField, ProjectPicker } from '../projects/NewIn.tsx'
import type { ProjectsState } from '../projects/state.tsx'
import { useAddressed } from '../router/router.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { Access } from '../stacks/Access.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { noStackErrors, portText, stackErrors, stackName, type StackErrors } from '../stacks/problems.ts'
import { Variables } from '../stacks/Variables.tsx'
import { acceptance } from './Approval.tsx'
import { appService, composeFor, firstPort, freePort, readPort, wayKey, waysOf, type Way } from './application.ts'
import type { Taken } from './controls.tsx'
import { nameOf, placeOf, RepositoryFields, sourceOf, type Found } from './RepositoryFields.tsx'
import { WayField } from './WayField.tsx'

/** What a person answers about an application. Without an answer, the panel has one. */
interface Answers {
  way?: Way
  name?: string
  port?: string
  hostPort?: string
  hostIp?: string
}

type Problems = Partial<Record<'port' | 'hostPort' | 'hostIp', string>>

/** Deploys the code of a repository or of a file: choosing it is enough, and the rest has an answer. */
export function DeployForm({ taken, projects }: { taken: Taken; projects: ProjectsState }) {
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
  const messagesOf = useDomainMessages()
  const [domain, setDomain] = useState(noDomain)
  const [wrongDomain, setWrongDomain] = useState<DomainMessages>({})
  /** What the person has to know before the first deployment. */
  const [checked, setChecked] = useState<StackCheck>()
  const form = useRef<HTMLFormElement>(null)
  const editor = useRef<EditorHandle>(null)

  const ways = found ? waysOf(found.look) : []
  const way = ways.find((one) => answers.way && wayKey(one) === wayKey(answers.way)) ?? ways[0]
  const ownFile = way !== undefined && way.file !== ''
  // The page of a project opens the form with it.
  const [asked, setAsked] = useAddressed<string>('project', '')
  const project = projects.list.find((item) => String(item.id) === asked)
  const prefix = project?.prefix ?? ''
  /** What the person writes, and the whole name. */
  const written = answers.name ?? (found ? stackNameFrom(nameOf(found), taken.names, prefix) : '')
  const name = nameIn(prefix, written)
  const port = answers.port ?? (found ? String(firstPort(found.look)) : '')
  const opens = port.trim() !== ''
  const hostPort = answers.hostPort ?? String(freePort(readPort(port) ?? 0, new Set(taken.ports.keys())))
  const hostIp = answers.hostIp ?? everybody
  const user = taken.ports.get(Number(hostPort))
  // With a domain, the server does not open a port for it.
  const named = domain.host.trim() !== ''
  const publishes = opens && !named
  const services = useServices(named && ownFile && found ? { file: '', variables, repository: { ...sourceOf(found), ...way } } : undefined)
  /** The service and the port that the domain goes to, as the server read the file. */
  const goalOf = (known: readonly StackCheckService[]) => {
    if (!ownFile) {
      return { service: appService, port }
    }
    const service = serviceFor(known, domain.service)
    return { service: service?.name ?? '', port: domain.port ?? likelyPort(service?.ports ?? []) }
  }
  const goal = goalOf(services)

  const answer = (part: Answers) => {
    setAnswers((current) => ({ ...current, ...part }))
    setErrors(noStackErrors)
    setProblems({})
  }
  const find = (next: Found | undefined) => {
    setFound(next)
    setErrors(noStackErrors)
    if (placeOf(next) !== placeOf(found)) {
      // The answers were about another application.
      setAnswers({})
      setProblems({})
      setWrongDomain({})
      setDomain((current) => ({ host: current.host, secure: current.secure }))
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
    const wrongName = written === '' ? 'required' : stackName.test(name) ? undefined : 'invalid_format'
    const wrong: Problems = {}
    if (!ownFile && (opens || named) && readPort(port) === undefined) {
      wrong.port = i18n.fieldProblem('port', 'invalid_port')
    }
    if (!ownFile && publishes) {
      if (readPort(hostPort) === undefined) {
        wrong.hostPort = i18n.fieldProblem('port', 'invalid_port')
      }
      if (!/^\[?[\da-f.:]+\]?$/i.test(hostIp.trim())) {
        wrong.hostIp = i18n.fieldProblem('hostIp', 'invalid_format')
      }
    }
    setProblems(wrong)
    setWrongDomain({})
    setErrors({ ...noStackErrors, name: wrongName && i18n.fieldProblem('stackName', wrongName) })
    if (wrongName || Object.keys(wrong).length > 0) {
      lead()
      return
    }
    await deploy()
  }

  /** Shows what is wrong with the domain. */
  const refuse = (wrong: DomainMessages) => {
    flushSync(() => {
      setChecked(undefined)
      setWrongDomain(wrong)
      setBusy(false)
    })
    lead()
  }

  /** accepted is what the person already read about the deployment. */
  const deploy = async (accepted?: StackCheck) => {
    if (!found || !way) {
      return
    }
    setBusy(true)
    const file = ownFile ? '' : composeFor({ port: opens ? readPort(port) : undefined, ...(named ? {} : { hostPort: readPort(hostPort) ?? 0, hostIp: hostIp.trim() }) })
    const body = { name, file, variables, repository: { ...sourceOf(found), ...way } }
    try {
      const check = accepted ?? (await call('stacksCheck', { body }))
      const { service, port: inner } = goalOf(check.services)
      if (named && service === '') {
        refuse(messagesOf({ service: 'required' }))
        return
      }
      if (!accepted && (check.access.length > 0 || check.unset.length > 0 || check.ports.length > 0)) {
        setChecked(check)
        setBusy(false)
        return
      }
      if (named) {
        const wrong = messagesOf(await prepare(call, domain, inner))
        if (Object.keys(wrong).length > 0) {
          refuse(wrong)
          return
        }
      }
      await call('stacksCreate', {
        body: { ...body, ...(accepted && ownFile ? acceptance(accepted) : {}), pull: (accepted?.access.length ?? 0) > 0, ...(project ? { project: project.id } : {}) },
      })
      if (named) {
        // The stack works without it, and its page can add it.
        const fields = fieldsFor({ kind: 'service', stack: name, service }, domain, inner)
        await call('domainsCreate', { body: fields }).catch((error: unknown) => toast.failure(error, t('domains.notAdded', { name: fields.host })))
      }
      toast.success(t('stacks.form.started', { name }))
      go(stackPath(name, 'deployments'))
    } catch (error) {
      // The page has to show it before the focus goes there.
      flushSync(() => {
        setChecked(undefined)
        setErrors(stackErrors(error, { file, variables }, i18n))
        setBusy(false)
      })
      lead()
    }
  }

  // The person does not see the file here, so what is wrong in it goes above.
  const spots = errors.file
  const access: readonly StackAccess[] = checked?.access ?? []

  return (
    <>
      <form ref={form} onSubmit={(event) => void submit(event)} noValidate className="flex max-w-3xl flex-col gap-5">
        <Card role="group" aria-label={t('git.deploy.code')}>
          <CardBody className="pt-1.5">
            <RepositoryFields found={found} onFind={find} />
          </CardBody>
        </Card>
        {found && way && (
          <Card role="group" aria-label={t('git.deploy.application')}>
            <CardHeader title={t('git.deploy.application')} />
            <CardBody className="flex flex-col gap-5">
              <FormError
                message={errors.form ?? spots[0]?.message}
                detail={errors.form ? errors.detail : spots.map((spot) => [spot.field, spot.detail].filter(Boolean).join(': ')).join('\n') || undefined}
              />
              <div className="grid grid-cols-1 items-start gap-5 sm:grid-cols-2">
                <ProjectPicker projects={projects} value={project ? asked : ''} onChange={setAsked} />
                <NameField
                  label={t('stacks.form.name')}
                  value={written}
                  onChange={(next) => answer({ name: next })}
                  prefix={prefix}
                  lower
                  taken={taken.names}
                  error={errors.name}
                  help={t('stacks.form.nameHelp')}
                  maxLength={63}
                />
                <WayField ways={ways} value={way} onChange={(next) => answer({ way: next })} />
              </div>
              {way.builder !== '' && !ownFile && !found.look.builders.includes(way.builder) && (
                <p className="flex items-start gap-2.5 rounded-lg bg-warn-soft px-4 py-3 text-sm text-warn">
                  <AlertIcon className="mt-0.5 size-4 shrink-0" />
                  <span>{t('git.deploy.unknown')}</span>
                </p>
              )}
              <div className="grid grid-cols-1 items-start gap-5 empty:hidden sm:grid-cols-2">
                {!ownFile && (
                  <TextField
                    label={t('git.deploy.port')}
                    name="port"
                    value={port}
                    onChange={(event) => answer({ port: event.target.value })}
                    error={problems.port}
                    inputMode="numeric"
                    maxLength={5}
                    autoComplete="off"
                  />
                )}
                <DomainFields
                  draft={domain}
                  onChange={(part) => {
                    setDomain((current) => ({ ...current, ...part }))
                    setWrongDomain({})
                    setErrors(noStackErrors)
                  }}
                  messages={wrongDomain}
                  {...(ownFile && { port: goal.port, services: services.map((service) => service.name), service: goal.service })}
                />
                {!ownFile && publishes && (
                  <>
                    <TextField
                      label={t('git.deploy.hostPort')}
                      name="hostPort"
                      value={hostPort}
                      onChange={(event) => answer({ hostPort: event.target.value })}
                      error={problems.hostPort}
                      help={user ? <span className="text-warn">{t('stacks.reach.used', { name: user })}</span> : undefined}
                      inputMode="numeric"
                      maxLength={5}
                      autoComplete="off"
                    />
                    <Reach label={t('git.deploy.reach')} help="" value={hostIp} onChange={(next) => answer({ hostIp: next })} error={problems.hostIp} />
                  </>
                )}
              </div>
              <Variables
                id="git-variables"
                value={variables}
                onChange={(next) => {
                  setVariables(next)
                  setErrors(noStackErrors)
                }}
                spots={errors.variables}
                help={t(ownFile ? 'stacks.form.variablesHelp' : 'git.deploy.variablesHelp')}
                placeholder="DATABASE_URL=postgres://…"
                editor={editor}
              />
              <div className="flex justify-end border-t border-line pt-4">
                <Button type="submit" variant="primary" disabled={busy}>
                  {t(busy ? 'stacks.form.deploying' : 'stacks.form.deploy')}
                </Button>
              </div>
            </CardBody>
          </Card>
        )}
      </form>
      <Modal open={checked !== undefined} onClose={() => setChecked(undefined)} title={t('stacks.confirm.title', { name })}>
        <ModalBody>
          {access.length > 0 && (
            <>
              <p className="text-sm text-ink">{t('git.deploy.access')}</p>
              <Access access={access} />
            </>
          )}
          {checked && checked.unset.length > 0 && <p className="text-sm break-words text-ink">{t('stacks.confirm.unset', { names: checked.unset.join(', ') })}</p>}
          {checked && checked.ports.length > 0 && <p className="text-sm break-words text-ink">{t('stacks.confirm.ports', { names: checked.ports.map(portText).join(', ') })}</p>}
        </ModalBody>
        <ModalFooter>
          <Button onClick={() => setChecked(undefined)} data-autofocus>
            {t('common.cancel')}
          </Button>
          <Button variant={access.length > 0 ? 'danger' : 'primary'} disabled={busy} onClick={() => void deploy(checked)}>
            {t(busy ? 'stacks.form.deploying' : access.length > 0 ? 'git.deploy.accessSubmit' : 'stacks.confirm.submit')}
          </Button>
        </ModalFooter>
      </Modal>
    </>
  )
}
