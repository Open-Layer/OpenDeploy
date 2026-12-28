import { useCallback, useState, type FormEvent } from 'react'
import { ApiError, call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { AlertRule } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { CheckField, FormError } from '../components/ui/Field.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { Cell } from '../components/ui/Rows.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'

/** A rule while somebody writes it: a number can be half written. */
interface Draft {
  kind: AlertRule['kind']
  enabled: boolean
  limit: string
  minutes: string
}

/** The numbers of a rule. A kind without one has a zero. */
function Numbers({ rule, draft, wrong, onChange }: { rule: AlertRule; draft: Draft; wrong: ReadonlySet<string>; onChange: (part: Partial<Draft>) => void }) {
  const { t } = useI18n()
  if (rule.limit === 0 && rule.minutes === 0) {
    return null
  }
  const days = rule.kind === 'certificate_ending'
  const failed = (field: string, most: number) => (wrong.has(`${rule.kind}.${field}`) ? t('alerts.rules.wrong', { most }) : undefined)
  return (
    <div className="flex shrink-0 gap-3 pl-7 sm:pl-0">
      {rule.limit > 0 && <Cell className="w-28" label={t(days ? 'alerts.rules.days' : 'alerts.rules.percent')} value={draft.limit} onChange={(limit) => onChange({ limit })} error={failed('limit', days ? 60 : 99)} />}
      {rule.minutes > 0 && <Cell className="w-28" label={t('alerts.rules.minutes')} value={draft.minutes} onChange={(minutes) => onChange({ minutes })} error={failed('minutes', 60)} />}
    </div>
  )
}

function Rules({ rules, onSaved }: { rules: readonly AlertRule[]; onSaved: () => void }) {
  const { t, problem } = useI18n()
  const toast = useToast()
  const [drafts, setDrafts] = useState<Draft[]>(() => rules.map(({ kind, enabled, limit, minutes }) => ({ kind, enabled, limit: String(limit), minutes: String(minutes) })))
  const [wrong, setWrong] = useState<ReadonlySet<string>>(new Set())
  const [failed, setFailed] = useState<string>()
  const [busy, setBusy] = useState(false)

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setWrong(new Set())
    setFailed(undefined)
    try {
      // What is not a number is a zero, which the panel refuses.
      const whole = (text: string) => (/^\d{1,2}$/.test(text.trim()) ? Number(text) : 0)
      await call('alertsSetRules', { body: { rules: drafts.map(({ kind, enabled, limit, minutes }) => ({ kind, enabled, limit: whole(limit), minutes: whole(minutes) })) } })
      toast.success(t('alerts.rules.saved'))
      onSaved()
    } catch (error) {
      const fields = error instanceof ApiError ? (error.problem?.errors ?? []) : []
      if (fields.length > 0) {
        setWrong(new Set(fields.map(({ field }) => field.split('.').slice(-2).join('.'))))
      } else {
        setFailed(problem(error instanceof ApiError ? error.code : 'unknown'))
      }
    }
    setBusy(false)
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate className="flex flex-col gap-4">
      <FormError message={failed} />
      <Card>
        <ul className="divide-y divide-line">
          {rules.map((rule) => {
            const draft = drafts.find(({ kind }) => kind === rule.kind)
            return (
              draft && (
                <li key={rule.kind} role="group" aria-label={t(`alerts.names.${rule.kind}`)} className="flex flex-col gap-3 px-5 py-4 sm:flex-row sm:items-center sm:justify-between">
                  <CheckField
                    label={t(`alerts.names.${rule.kind}`)}
                    help={t(`alerts.rules.when.${rule.kind}`)}
                    checked={draft.enabled}
                    onChange={(event) => setDrafts(drafts.map((one) => (one === draft ? { ...one, enabled: event.target.checked } : one)))}
                  />
                  {draft.enabled && <Numbers rule={rule} draft={draft} wrong={wrong} onChange={(part) => setDrafts(drafts.map((one) => (one === draft ? { ...one, ...part } : one)))} />}
                </li>
              )
            )
          })}
        </ul>
      </Card>
      <div className="flex flex-wrap items-center justify-between gap-3">
        <p className="min-w-0 flex-1 basis-60 text-[13px] text-muted">{t('alerts.rules.help')}</p>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'common.saving' : 'common.save')}
        </Button>
      </div>
    </form>
  )
}

/** Says when there is an alert of each kind. */
export function RulesForm() {
  const rules = useQuery(useCallback(() => call('alertsRules'), []))
  if (rules.data) {
    return <Rules rules={rules.data} onSaved={rules.reload} />
  }
  return rules.error ? <LoadError error={rules.error} onRetry={rules.reload} /> : <CardSkeleton />
}
