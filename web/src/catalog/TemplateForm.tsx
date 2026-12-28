import { useEffect, useId, useRef, useState, type FormEvent } from 'react'
import { ApiError } from '../api/client.ts'
import { Button } from '../components/ui/Button.tsx'
import { FormError, TextField } from '../components/ui/Field.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { CodeEditor, type EditorHandle } from '../editor/CodeEditor.tsx'
import { OpenFile } from '../editor/OpenFile.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useDraft, type StackDraft } from '../stacks/drafts.tsx'
import { noStackErrors, stackErrors, type StackErrors } from '../stacks/problems.ts'
import { linesOf, Spots } from '../stacks/Spots.tsx'
import { useServer } from '../servers/ServersProvider.tsx'

const example = `services:
  web:
    image: nginx:\${VERSION:-alpine}
    restart: unless-stopped
    ports:
      - \${ADDRESS:-0.0.0.0}:\${PORT:-8080}:80
    volumes:
      - site:/usr/share/nginx/html

volumes:
  site:
`

/** The part of the file that describes it, for one that does not have it. */
const block = `
x-opendeploy:
  title: My application
  category: web
  description: What it is, in one sentence.
`

const exampleQuestions = `  variables:
    PORT:
      type: port
      opens: http
      label: Port
    ADDRESS:
      type: address
      label: Who can reach it
`

const types = ['text', 'number', 'port', 'password', 'boolean', 'address', 'choice'] as const

interface TemplateFormProps {
  /** The template to change. Without it, the form adds one. */
  id?: string
  name: string
  file: string
  /** Tells apart the drafts of the forms that start from something else. */
  draftKey: string
  /** What the person has to know before saving it. */
  note?: string
}

/** The name and the file of a custom template. */
export function TemplateForm({ id, name, file, draftKey, note }: TemplateFormProps) {
  const i18n = useI18n()
  const { call, go } = useServer()
  const { t } = i18n
  const toast = useToast()
  const initial: StackDraft = { name, file, variables: '', base: '' }
  const { draft, restored, change, reset } = useDraft(`template/${draftKey}`, initial)
  const [errors, setErrors] = useState<StackErrors>(noStackErrors)
  const [busy, setBusy] = useState(false)
  const editor = useRef<EditorHandle>(null)
  const nameField = useRef<HTMLInputElement>(null)
  const form = useRef<HTMLDivElement>(null)
  const uid = useId()
  const dirty = draft.name !== name || draft.file !== file

  // The browser asks before it closes a page with something that is not saved.
  useEffect(() => {
    if (!dirty) {
      return
    }
    const ask = (event: BeforeUnloadEvent) => event.preventDefault()
    addEventListener('beforeunload', ask)
    return () => removeEventListener('beforeunload', ask)
  }, [dirty])

  const edit = (part: Partial<StackDraft>) => {
    change(part)
    setErrors(noStackErrors)
  }
  const refuse = (found: StackErrors) => {
    setErrors(found)
    requestAnimationFrame(() => {
      const line = found.file.find((spot) => spot.line !== undefined)?.line
      if (found.name !== undefined) {
        nameField.current?.focus()
      } else if (line !== undefined) {
        editor.current?.goTo(line)
      }
      form.current?.querySelector('[role="alert"]')?.scrollIntoView({ block: 'nearest' })
    })
  }

  const save = async (event: FormEvent) => {
    event.preventDefault()
    if (draft.file.trim() === '') {
      refuse({ ...noStackErrors, file: [{ line: undefined, field: '', message: i18n.fieldProblem('stackFile', 'required'), detail: undefined }] })
      return
    }
    setBusy(true)
    try {
      const body = { name: draft.name.trim(), file: draft.file }
      const saved = id === undefined ? await call('templatesCreate', { body }) : await call('templatesUpdate', { path: { id }, body })
      reset()
      toast.success(t(id === undefined ? 'catalog.editor.created' : 'catalog.editor.updated', { name: saved.name }))
      go('/catalog')
    } catch (error) {
      setBusy(false)
      if (error instanceof ApiError && error.code === 'template.name_taken') {
        refuse({ ...noStackErrors, name: i18n.problem(error.code) })
        return
      }
      refuse(stackErrors(error, { file: draft.file, variables: '' }, i18n))
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      {note && <p className="mb-5 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">{note}</p>}
      {restored && dirty && (
        <p className="mb-5 flex flex-wrap items-center gap-x-3 gap-y-1 rounded-xl bg-info-soft px-4 py-3 text-sm text-info">
          {t('catalog.editor.restoredDraft')}
          <button
            type="button"
            onClick={() => {
              reset(initial)
              setErrors(noStackErrors)
            }}
            className="cursor-pointer rounded font-medium underline underline-offset-2"
          >
            {t('stacks.form.discard')}
          </button>
        </p>
      )}
      <div ref={form} className="grid grid-cols-1 items-start gap-6 lg:grid-cols-[minmax(0,1fr)_21rem]">
        <div className="flex min-w-0 flex-col gap-5">
          <FormError message={errors.form} detail={errors.detail} />
          <div className="max-w-md">
            <TextField
              label={t('catalog.form.name')}
              name="name"
              ref={nameField}
              value={draft.name}
              onChange={(event) => edit({ name: event.target.value })}
              error={errors.name}
              help={t('catalog.editor.nameHelp')}
              maxLength={64}
              autoComplete="off"
              optional
            />
          </div>
          <div className="flex flex-col gap-2">
            <CodeEditor
              label={t('stacks.form.file')}
              language="yaml"
              value={draft.file}
              onChange={(next) => edit({ file: next })}
              marked={linesOf(errors.file)}
              invalid={errors.file.length > 0}
              describedBy={errors.file.length > 0 ? `${uid}-file` : undefined}
              className="h-[calc(100dvh-28.5rem)] min-h-72"
              handle={editor}
              aside={
                <>
                  {draft.file === '' ? (
                    <Button variant="ghost" size="sm" onClick={() => edit({ file: example + block + exampleQuestions })}>
                      {t('stacks.form.example')}
                    </Button>
                  ) : (
                    !/^x-opendeploy:/m.test(draft.file) && (
                      <Button variant="ghost" size="sm" onClick={() => edit({ file: `${draft.file.trimEnd()}\n${block}` })}>
                        {t('catalog.editor.describe')}
                      </Button>
                    )
                  )}
                  <OpenFile onOpen={(next) => edit({ file: next })} onRefuse={(message) => refuse({ ...noStackErrors, file: [{ line: undefined, field: '', message, detail: undefined }] })} />
                </>
              }
            />
            <Spots id={`${uid}-file`} spots={errors.file} editor={editor} />
          </div>
        </div>
        <section aria-label={t('catalog.editor.helpTitle')} className="flex min-w-0 flex-col gap-3 text-[13px] text-muted">
          <h2 className="font-medium text-ink">{t('catalog.editor.helpTitle')}</h2>
          <p>{t('catalog.editor.helpVariables')}</p>
          <dl className="flex flex-col gap-2">
            <div>
              <dt className="font-mono text-xs text-ink">{'${PORT:-8080}'}</dt>
              <dd>{t('catalog.editor.helpDefault')}</dd>
            </div>
            <div>
              <dt className="font-mono text-xs text-ink">{'${PASSWORD:?}'}</dt>
              <dd>{t('catalog.editor.helpRequired')}</dd>
            </div>
          </dl>
          <p>{t('catalog.editor.helpBlock')}</p>
          <dl className="flex flex-col gap-2">
            {types.map((type) => (
              <div key={type} className="grid grid-cols-[5.5rem_minmax(0,1fr)] gap-x-2">
                <dt className="font-mono text-xs leading-5 text-ink">{type}</dt>
                <dd>{t(`catalog.editor.types.${type}`)}</dd>
              </div>
            ))}
          </dl>
        </section>
      </div>
      <div className="sticky bottom-0 z-10 -mx-1 mt-4 flex justify-end gap-2 border-t border-line bg-canvas px-1 py-3">
        <Button onClick={() => go('/catalog')}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'common.saving' : 'common.save')}
        </Button>
      </div>
    </form>
  )
}
