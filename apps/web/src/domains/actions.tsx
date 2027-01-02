import { useState, type ReactNode } from 'react'
import type { Domain } from '../api/schema.ts'
import { LockIcon, PencilIcon, TrashIcon } from '../components/icons.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import type { Action } from '../components/ui/Menu.tsx'
import { Modal } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { useServer } from '../servers/ServersProvider.tsx'
import { DomainForm, type App } from './DomainForm.tsx'
import { fieldsFor, isPlain, isPublic, isWild, targetOf, type PlainDomain } from './names.ts'
import type { DomainsOfServer } from './state.tsx'

type Dialog = { kind: 'add' } | { kind: 'edit'; domain: PlainDomain } | { kind: 'delete'; domain: Domain }

interface DomainActions {
  /** Whether the person can add a domain: the first one of a server turns its proxy on, and only an administrator can do it. */
  adds: boolean
  add: () => void
  /** What the person can do with a domain. */
  of: (domain: Domain) => Action[]
  /** The dialogs of these actions. */
  dialogs: ReactNode
}

/** What a page does with the domains of a server, or with the ones of an application. */
export function useDomainActions(state: DomainsOfServer | undefined, reload: () => void, app?: App): DomainActions {
  const { t } = useI18n()
  const { call, can } = useServer()
  const toast = useToast()
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const manages = can('domains.manage')
  const on = state?.proxy.on === true

  const turn = async (domain: PlainDomain) => {
    const secure = domain.tls === 'none'
    try {
      await call('domainsUpdate', { path: { id: domain.id }, body: fieldsFor(targetOf(domain), { host: domain.host, secure }, String(domain.port)) })
      toast.seen(t(secure ? 'domains.https.turnedOn' : 'domains.https.turnedOff', { name: domain.host }))
      reload()
    } catch (error) {
      toast.failure(error)
    }
  }

  return {
    adds: manages && (on || (state !== undefined && can('host.access'))),
    add: () => setDialog({ kind: 'add' }),
    of: (domain) => {
      if (!manages || (domain.protected && !can('host.access'))) {
        return []
      }
      const actions: Action[] = []
      if (on && isPlain(domain)) {
        actions.push({ label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', domain }) })
        // Nobody signs a name that only a private network knows.
        if (domain.tls === 'automatic' || state?.proxy.authority !== '' || (isPublic(domain.host) && !isWild(domain.host))) {
          actions.push({ label: t(domain.tls === 'none' ? 'domains.https.turnOn' : 'domains.https.turnOff'), icon: <LockIcon className="size-4" />, onSelect: () => void turn(domain) })
        }
      }
      actions.push({ label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', domain }) })
      return actions
    },
    dialogs: (
      <Modal
        open={dialog !== undefined}
        onClose={close}
        title={dialog === undefined ? '' : dialog.kind === 'add' ? t('domains.add') : t(dialog.kind === 'edit' ? 'domains.editTitle' : 'domains.delete.title', { name: dialog.domain.host })}
      >
        {dialog?.kind === 'add' && <DomainForm app={app} onClose={close} onDone={reload} />}
        {dialog?.kind === 'edit' && <DomainForm domain={dialog.domain} app={app} onClose={close} onDone={reload} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={t('domains.delete.body')}
            submit={t('domains.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('domainsDelete', { path: { id: dialog.domain.id } })
              toast.seen(t('domains.delete.done', { name: dialog.domain.host }))
              reload()
            }}
          />
        )}
      </Modal>
    ),
  }
}
