import { useRef, useState, type FormEvent } from 'react'
import type { ContainerSummary, StackAccess, StackSummary, TemplateDetail, TemplateQuestion } from '../api/schema.ts'
import { AlertIcon } from '../components/icons.tsx'
import { Button, LinkButton } from '../components/ui/Button.tsx'
import { Card, CardBody, CardHeader } from '../components/ui/Card.tsx'
import { CheckField, FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { Access } from '../stacks/Access.tsx'
import { stackPath } from '../stacks/controls.tsx'
import { noStackErrors, stackErrors, stackName, type StackErrors } from '../stacks/problems.ts'
import { answerProblems, everybody, firstAnswers, onlyServer, portsInUse, stackNameFrom, textIn, variablesOf, type AnswerProblem } from './install.ts'
import { useServer } from '../servers/ServersProvider.tsx'

interface AnswerProps {
  question: TemplateQuestion
  value: string
  onChange: (value: string) => void
  problem: AnswerProblem | undefined
  /** The container that uses each port of the server. */
  used: ReadonlyMap<number, string>
}

/** The answer of a question about who reaches the ports. */
function Reach({ label, help, value, onChange, error }: { label: string; help: string; value: string; onChange: (value: string) => void; error: string | undefined }) {
  const { t } = useI18n()
  const [other, setOther] = useState(value !== everybody && value !== onlyServer)
  const choice = other ? 'other' : value
  return (
    <>
      <SelectField
        label={label}
        value={choice}
        onChange={(next) => {
          setOther(next === 'other')
          onChange(next === 'other' ? '' : next)
        }}
        options={[
          { value: everybody, label: t('catalog.reach.everybody') },
          { value: onlyServer, label: t('catalog.reach.server') },
          { value: 'other', label: t('catalog.reach.choose') },
        ]}
        help={[help, choice === everybody ? t('catalog.reach.everybodyHelp') : choice === onlyServer ? t('catalog.reach.serverHelp') : ''].filter(Boolean).join(' ')}
      />
      {other && (
        <TextField
          label={t('catalog.reach.address')}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          error={error}
          help={t('catalog.reach.addressHelp')}
          placeholder="192.168.1.10"
          autoComplete="off"
          autoCapitalize="none"
          spellCheck={false}
        />
      )}
    </>
  )
}

function Answer({ question, value, onChange, problem, used }: AnswerProps) {
  const { t, locale } = useI18n()
  const { name, type, required, choices } = question
  const label = textIn(locale, question.label) || name
  const help = textIn(locale, question.help)
  const error = problem && t(`catalog.answers.${problem}`)
  // What the file does without an answer is not known when it has no default.
  const optional = !required && question.default === ''
  const plain = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  switch (type) {
    case 'boolean':
      return <CheckField label={label} help={help} checked={value === 'true'} onChange={(event) => onChange(String(event.target.checked))} />
    case 'choice':
      return (
        <SelectField
          label={label}
          help={help}
          error={error}
          value={value}
          onChange={onChange}
          options={[...(value === '' || optional ? [{ value: '', label: t('catalog.answers.none') }] : []), ...choices.map((choice) => ({ value: choice, label: choice }))]}
        />
      )
    case 'address':
      return <Reach label={label} help={help} value={value} onChange={onChange} error={error} />
    case 'password':
      return (
        <PasswordField
          label={label}
          help={help || (question.generate > 0 ? t('catalog.answers.generated') : undefined)}
          error={error}
          optional={optional}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          autoComplete="new-password"
        />
      )
    case 'port': {
      const container = used.get(Number(value))
      return (
        <TextField
          label={label}
          help={container ? <span className="text-warn">{t('catalog.answers.used', { name: container })}</span> : help}
          error={error}
          optional={optional}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          inputMode="numeric"
          maxLength={5}
          {...plain}
        />
      )
    }
    default:
      return (
        <TextField
          label={label}
          help={help}
          error={error}
          optional={optional}
          value={value}
          onChange={(event) => onChange(event.target.value)}
          inputMode={type === 'number' ? 'numeric' : undefined}
          {...plain}
        />
      )
  }
}

interface InstallFormProps {
  template: TemplateDetail
  /** What the server has when the page opens. */
  stacks: readonly StackSummary[]
  containers: readonly ContainerSummary[]
}

/** The questions of a template, already answered, and the button that installs it. */
export function InstallForm({ template, stacks, containers }: InstallFormProps) {
  const i18n = useI18n()
  const { server, call, go } = useServer()
  const { t, locale } = i18n
  const toast = useToast()
  const { questions } = template
  const [used] = useState(() => {
    const ports = new Map(portsInUse(containers))
    // The panel can run without a container, and only on its own server.
    const own = server.local ? Number(location.port) : 0
    if (own > 0 && !ports.has(own)) {
      ports.set(own, 'OpenDeploy')
    }
    return ports
  })
  const [name, setName] = useState(() => stackNameFrom(template.custom ? template.name : template.id, new Set(stacks.map((stack) => stack.name))))
  const [answers, setAnswers] = useState(() => firstAnswers(questions, new Set(used.keys())))
  const [errors, setErrors] = useState<StackErrors>(noStackErrors)
  const [problems, setProblems] = useState<Readonly<Record<string, AnswerProblem>>>({})
  const [busy, setBusy] = useState(false)
  /** What the template can do with the server, until the person accepts it. */
  const [access, setAccess] = useState<readonly StackAccess[]>([])
  const form = useRef<HTMLFormElement>(null)

  /** Takes the person to the first thing that is wrong. */
  const lead = () =>
    requestAnimationFrame(() => {
      const first = form.current?.querySelector<HTMLElement>('[aria-invalid="true"], [role="alert"]')
      first?.focus()
      first?.scrollIntoView({ block: 'center' })
    })

  const install = async (event: FormEvent) => {
    event.preventDefault()
    const found = answerProblems(questions, answers)
    const wrongName = name === '' ? 'required' : stackName.test(name) ? undefined : 'invalid_format'
    setProblems(found)
    setErrors({ ...noStackErrors, name: wrongName && i18n.fieldProblem('stackName', wrongName) })
    if (wrongName || Object.keys(found).length > 0) {
      lead()
      return
    }
    await create(false)
  }

  /** Installs the template. Without accepted, it asks before giving it access to the server. */
  const create = async (accepted: boolean) => {
    setBusy(true)
    const texts = { file: template.file, variables: variablesOf(questions, answers) }
    try {
      if (!accepted) {
        const check = await call('stacksCheck', { body: { ...texts, name } })
        if (check.access.length > 0) {
          setAccess(check.access)
          setBusy(false)
          return
        }
      }
      // Somebody without that access can have given the name of an image to
      // another one, so the images come from their registry again.
      await call('stacksCreate', { body: { ...texts, name, pull: accepted } })
      toast.success(t('stacks.form.started', { name }))
      go(stackPath(name))
    } catch (error) {
      setAccess([])
      setErrors(stackErrors(error, texts, i18n))
      setBusy(false)
      lead()
    }
  }

  // The person does not see the file, so what is wrong in it goes above.
  const spots = [...errors.file, ...errors.variables]
  const opens = questions.some((question) => question.opens === 'http')
  const asksReach = questions.some((question) => question.type === 'address')
  const after = textIn(locale, template.after)

  return (
    <>
      <form ref={form} onSubmit={(event) => void install(event)} noValidate className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <Card>
          <CardBody className="flex flex-col gap-5 pt-5">
            <FormError
              message={errors.form ?? spots[0]?.message}
              detail={errors.form ? errors.detail : spots.map((spot) => [spot.field, spot.detail].filter(Boolean).join(': ')).join('\n') || undefined}
            />
            <TextField
              label={t('catalog.form.name')}
              name="name"
              value={name}
              onChange={(event) => setName(event.target.value)}
              error={errors.name}
              help={t('stacks.form.nameHelp')}
              maxLength={63}
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
            {questions.map((question) => (
              <Answer
                key={question.name}
                question={question}
                value={answers[question.name] ?? ''}
                onChange={(value) => {
                  setAnswers((current) => ({ ...current, [question.name]: value }))
                  setProblems(({ [question.name]: _, ...rest }) => rest)
                }}
                problem={problems[question.name]}
                used={used}
              />
            ))}
            <div className="flex justify-end border-t border-line pt-4">
              <Button type="submit" variant="primary" disabled={busy}>
                {t(busy ? 'catalog.installing' : 'catalog.install')}
              </Button>
            </div>
          </CardBody>
        </Card>
        <div className="flex min-w-0 flex-col gap-4">
          <Card role="group" aria-label={t('catalog.form.about')}>
            <CardHeader title={t('catalog.form.about')} />
            <CardBody className="flex flex-col gap-3 text-[13px] text-muted">
              <p className="break-words text-ink">{textIn(locale, template.description) || t('catalog.noDescription')}</p>
              {after !== '' && <p className="break-words">{after}</p>}
              {template.website !== '' && (
                <div>
                  <LinkButton size="sm" href={template.website} aria-label={t('catalog.websiteOf', { name: template.name })}>
                    {t('catalog.website')}
                  </LinkButton>
                </div>
              )}
            </CardBody>
          </Card>
          {(opens || !asksReach) && (
            <div className="flex items-start gap-2.5 rounded-xl bg-warn-soft px-4 py-3 text-[13px] text-warn">
              <AlertIcon className="mt-0.5 size-4 shrink-0" />
              <div className="flex min-w-0 flex-col gap-1.5">
                {opens && <p>{t('catalog.form.noHttps')}</p>}
                {!asksReach && <p>{t('catalog.form.portsInFile')}</p>}
              </div>
            </div>
          )}
          <details className="group rounded-xl border border-line bg-surface shadow-card">
            <summary className="cursor-pointer rounded-xl px-5 py-3 text-[13px] font-medium text-muted hover:text-ink">{t('catalog.form.file')}</summary>
            <pre tabIndex={0} aria-label={t('stacks.form.file')} className="max-h-96 overflow-auto border-t border-line px-5 py-3 font-mono text-xs leading-5 text-ink">
              {template.file}
            </pre>
          </details>
        </div>
      </form>
      <Modal open={access.length > 0} onClose={() => setAccess([])} title={t('catalog.access.title', { name: template.name })}>
        <ModalBody>
          <p className="text-sm text-ink">{t('catalog.access.body')}</p>
          <Access access={access} />
          <p className="text-[13px] text-muted">{t('catalog.access.images')}</p>
        </ModalBody>
        <ModalFooter>
          <Button onClick={() => setAccess([])} data-autofocus>
            {t('common.cancel')}
          </Button>
          <Button variant="danger" disabled={busy} onClick={() => void create(true)}>
            {t(busy ? 'catalog.installing' : 'catalog.access.submit')}
          </Button>
        </ModalFooter>
      </Modal>
    </>
  )
}
