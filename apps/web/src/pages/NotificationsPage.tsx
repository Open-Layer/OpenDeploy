import { useCallback, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { NotificationChannel } from '../api/schema.ts'
import { BellIcon, PauseIcon, PencilIcon, PlayIcon, PlusIcon, SendIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { Tabs } from '../components/ui/Tabs.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatClock } from '../lib/format.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { ChannelForm } from '../monitoring/ChannelForm.tsx'
import { channelsPath, rulesPath, sendProblem, whereOf } from '../monitoring/channels.ts'
import { RulesForm } from '../monitoring/RulesForm.tsx'

type Dialog = { kind: 'add' } | { kind: 'edit' | 'delete'; channel: NotificationChannel }

const grid = 'grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3'

function ChannelState({ channel }: { channel: NotificationChannel }) {
  const { t } = useI18n()
  if (!channel.enabled) {
    return <Badge>{t('notifications.states.off')}</Badge>
  }
  if (channel.problem !== '') {
    return (
      <Badge tone="danger" dot>
        {t('notifications.states.failing')}
      </Badge>
    )
  }
  return (
    <Badge tone="ok" dot>
      {t('notifications.states.on')}
    </Badge>
  )
}

/** The ways to notify: email, Telegram and webhooks. */
function Channels() {
  const { t, locale, problem } = useI18n()
  const toast = useToast()
  const list = useQuery(
    useCallback(() => call('notificationsList'), []),
    { refreshMs: 30_000 },
  )
  const users = useQuery(useCallback(() => call('usersList'), []))
  const people = users.data ?? []
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const all = list.data ?? []
  const add = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'add' })}>
      <PlusIcon className="size-[18px]" />
      {t('notifications.add')}
    </Button>
  )

  const run = async (action: () => Promise<unknown>, done: string) => {
    try {
      await action()
      toast.success(done)
    } catch (error) {
      toast.failure(error)
    }
    list.reload()
  }
  const turn = ({ id, name, kind, enabled, language, kinds, allServers, servers, settings }: NotificationChannel) =>
    run(() => call('notificationsUpdate', { path: { id }, body: { name, kind, enabled: !enabled, language, kinds, allServers, servers, settings } }), t(enabled ? 'notifications.turnedOff' : 'notifications.turnedOn', { name }))
  const test = ({ id, name }: NotificationChannel) => run(() => call('notificationsTest', { path: { id } }), t('notifications.tested', { name }))

  return (
    <>
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className={grid}>
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<BellIcon />} title={t('notifications.empty.title')} body={t('notifications.empty.body')}>
          <div className="mt-1">{add}</div>
        </Notice>
      ) : (
        <>
          <div className="mb-4 flex justify-end">{add}</div>
          <ul className={grid}>
            {all.map((channel) => (
              <li key={channel.id}>
                <ResourceCard
                  name={channel.name}
                  detail={whereOf(channel.kind, channel.settings, people)}
                  onOpen={() => setDialog({ kind: 'edit', channel })}
                  actions={[
                    { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', channel }) },
                    { label: t('notifications.test'), icon: <SendIcon className="size-4" />, onSelect: () => void test(channel) },
                    { label: t(channel.enabled ? 'notifications.turnOff' : 'notifications.turnOn'), icon: channel.enabled ? <PauseIcon className="size-4" /> : <PlayIcon className="size-4" />, onSelect: () => void turn(channel) },
                    { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', channel }) },
                  ]}
                  badges={
                    <>
                      <ChannelState channel={channel} />
                      <Badge>{t(`notifications.kinds.${channel.kind}`)}</Badge>
                    </>
                  }
                >
                  {channel.problem !== '' && (
                    <div className="text-ink">
                      <p>{problem(sendProblem(channel.problem))}</p>
                      {channel.detail !== '' && <p className="mt-1 font-mono text-xs break-words text-muted">{channel.detail}</p>}
                    </div>
                  )}
                  <p>{channel.kinds.length === 0 ? t('notifications.allKinds') : t('notifications.someKinds', { count: channel.kinds.length })}</p>
                  {!channel.allServers && <p>{t('notifications.someServers', { count: channel.servers.length })}</p>}
                  {channel.waiting > 0 && <p>{t('notifications.waiting', { count: channel.waiting })}</p>}
                  <p>{channel.sentAt ? t('notifications.lastSent', { when: formatClock(locale, channel.sentAt) }) : t('notifications.neverSent')}</p>
                </ResourceCard>
              </li>
            ))}
          </ul>
        </>
      )}
      <Modal open={dialog !== undefined} onClose={close} title={dialog === undefined ? '' : dialog.kind === 'add' ? t('notifications.add') : t(dialog.kind === 'edit' ? 'notifications.editTitle' : 'notifications.delete.title', { name: dialog.channel.name })}>
        {dialog?.kind === 'add' && <ChannelForm people={people} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'edit' && <ChannelForm people={people} channel={dialog.channel} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={t('notifications.delete.body')}
            submit={t('common.delete')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('notificationsDelete', { path: { id: dialog.channel.id } })
              toast.success(t('notifications.delete.done', { name: dialog.channel.name }))
              list.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}

/** Who the panel tells about the problems, and which ones. */
export function NotificationsPage({ tab = 'channels' }: { tab?: 'channels' | 'rules' }) {
  const { t } = useI18n()
  usePageTitle(t('notifications.title'))
  return (
    <>
      <PageHeader title={t('notifications.title')} subtitle={t('notifications.subtitle')} />
      <Tabs
        label={t('notifications.title')}
        tabs={[
          { to: channelsPath, label: t('notifications.tabs.channels'), current: tab === 'channels' },
          { to: rulesPath, label: t('notifications.tabs.rules'), current: tab === 'rules' },
        ]}
      />
      {tab === 'channels' ? <Channels /> : <RulesForm />}
    </>
  )
}
