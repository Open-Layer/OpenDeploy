import { useCallback, useEffect, useRef, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { PanelVersion } from '../api/schema.ts'
import { DownloadIcon, LinkIcon, RefreshIcon } from '../components/icons.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button, LinkButton } from '../components/ui/Button.tsx'
import { Section } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { newsPage, upgradeGuide } from './release.ts'

/** How often the page asks whether the new version is there. */
const patience = 2000

/** Whether the panel has the last version, in words. */
function Newest({ panel }: { panel: PanelVersion }) {
  const { t, locale } = useI18n()
  if (panel.latest === '') {
    return <p className="text-sm text-muted">{t(panel.checkFailed ? 'panel.checkFailed' : 'panel.unknown')}</p>
  }
  return (
    <div className="flex flex-col gap-1 text-sm">
      <p className="text-ink">{panel.newer ? t('panel.available', { version: panel.latest }) : t('panel.newest')}</p>
      <p className="text-[13px] text-muted">
        {panel.checkFailed ? t('panel.checkFailed') : panel.checkedAt !== null && t('panel.checkedAt', { when: formatDateTime(locale, panel.checkedAt) })}
      </p>
    </div>
  )
}

/** The version of the panel, and the button to have the last one. */
export function PanelSection() {
  const { t, locale, problem } = useI18n()
  const toast = useToast()
  const [updating, setUpdating] = useState(false)
  const [looking, setLooking] = useState(false)
  const [asking, setAsking] = useState(false)
  // The panel does not answer while another one takes its place.
  const { data, error, reload } = useQuery(
    useCallback(() => call('panelVersion'), []),
    { refreshMs: updating ? patience : undefined },
  )
  const first = useRef<string>(undefined)
  useEffect(() => {
    if (!data) {
      return
    }
    first.current ??= data.version
    if (first.current !== data.version) {
      // The interface is the one of the version of before.
      location.reload()
    }
    setUpdating(data.updating !== '')
  }, [data])

  const look = async () => {
    setLooking(true)
    try {
      await call('panelCheck')
    } catch (error) {
      toast.failure(error)
    }
    reload()
    setLooking(false)
  }

  if (!data) {
    return <Section title={t('panel.title')}>{error ? <FormError message={problem(error.code)} /> : <div aria-hidden="true" className="h-16 animate-pulse rounded-lg bg-raised" />}</Section>
  }
  return (
    <Section title={t('panel.title')}>
      <div className="flex items-center gap-2 text-sm">
        <span className="text-muted">{t('panel.current')}</span>
        <span className="font-medium text-ink tabular-nums">{data.version}</span>
      </div>
      <div role="status" className="flex flex-col gap-4">
        {data.updating !== '' ? (
          <div className="flex flex-col items-start gap-2 text-sm text-muted">
            <Badge tone="info" dot="pulse">
              {t('panel.updating', { version: data.updating })}
            </Badge>
            <p>{t('panel.wait')}</p>
          </div>
        ) : (
          <>
            {data.failure && <FormError message={t('panel.failed', { version: data.failure.version })} detail={data.failure.detail} />}
            <Newest panel={data} />
            {data.newer && !data.updates && <p className="text-[13px] text-muted">{t('panel.byHand')}</p>}
          </>
        )}
      </div>
      {data.updating === '' && (
        <div className="flex flex-wrap gap-2">
          {data.newer &&
            (data.updates ? (
              <Button variant="primary" onClick={() => setAsking(true)}>
                <DownloadIcon className="size-4" />
                {t('panel.update', { version: data.latest })}
              </Button>
            ) : (
              <LinkButton variant="primary" href={upgradeGuide}>
                <LinkIcon className="size-4" />
                {t('panel.guide')}
              </LinkButton>
            ))}
          <Button onClick={() => void look()} disabled={looking}>
            <RefreshIcon className="size-4" />
            {t(looking ? 'panel.looking' : 'panel.look')}
          </Button>
          {data.newer && (
            <LinkButton href={newsPage(data.latest)}>
              <LinkIcon className="size-4" />
              {t('panel.news')}
            </LinkButton>
          )}
        </div>
      )}
      <Modal ofPanel open={asking} onClose={() => setAsking(false)} title={t('panel.ask', { version: data.latest })}>
        <Confirm
          body={t('panel.askBody')}
          submit={t('panel.submit')}
          submitting={t('panel.submitting')}
          insist={{ code: 'server.busy', body: t('servers.insist'), submit: t('panel.submitAnyway') }}
          onClose={() => setAsking(false)}
          onConfirm={async (force) => {
            await call('panelUpdate', { body: { version: data.latest, language: locale, force } })
            setUpdating(true)
          }}
        />
      </Modal>
    </Section>
  )
}
