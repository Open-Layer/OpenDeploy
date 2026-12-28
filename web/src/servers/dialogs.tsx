import { useCallback, useState } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { Server } from '../api/schema.ts'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { Code } from '../components/ui/Facts.tsx'
import { FormError } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { Line } from './Trouble.tsx'

/** Lets an administrator go on while something changes on a server. */
function useInsist(submit: string) {
  const { t } = useI18n()
  return { code: 'server.busy', body: t('servers.insist'), submit }
}

interface DialogProps {
  server: Server
  onClose: () => void
  onDone: () => void
}

/** The key of the panel for the servers, and the way to have another one. */
export function KeyDialog({ onClose, onDone }: Omit<DialogProps, 'server'>) {
  const { t, locale, problem } = useI18n()
  const toast = useToast()
  const key = useQuery(useCallback(() => call('serversKey'), []))
  const [renewing, setRenewing] = useState(false)
  const insist = useInsist(t('servers.key.renewAnyway'))

  if (renewing) {
    return (
      <Confirm
        body={
          <>
            <p className="font-medium text-ink">{t('servers.key.renewTitle')}</p>
            <p className="mt-2">{t('servers.key.renewBody')}</p>
          </>
        }
        submit={t('servers.key.renew')}
        submitting={t('common.saving')}
        onClose={() => setRenewing(false)}
        insist={insist}
        onConfirm={async (force) => {
          await call('serversRenewKey', { query: { force } })
          toast.success(t('servers.key.renewed'))
          key.reload()
          onDone()
        }}
      />
    )
  }
  return (
    <>
      <ModalBody>
        <p className="text-sm text-muted">{t('servers.key.help')}</p>
        {key.data ? (
          <>
            <Line text={key.data.publicKey} label={t('servers.key.copy')} />
            <p className="text-[13px] text-muted">{t('servers.key.since', { when: formatDateTime(locale, key.data.createdAt) })}</p>
          </>
        ) : (
          <FormError message={key.error && problem(key.error.code)} />
        )}
      </ModalBody>
      <ModalFooter>
        <Button onClick={() => setRenewing(true)} disabled={!key.data} className="sm:mr-auto">
          {t('servers.key.renew')}
        </Button>
        <Button variant="primary" onClick={onClose}>
          {t('common.close')}
        </Button>
      </ModalFooter>
    </>
  )
}

/** Shows the fingerprint that a server has now, next to the one that it had. */
export function TrustDialog({ server, onClose, onDone }: DialogProps) {
  const { t, problem } = useI18n()
  const toast = useToast()
  const { id, name, address, connection } = server
  const { username = '', port = 0, fingerprint = '' } = connection ?? {}
  const insist = useInsist(t('servers.trust.submitAnyway'))
  // Without a fingerprint, the panel says the one that it finds.
  const found = useQuery(useCallback(() => call('serversCheck', { body: { address, username, port } }), [address, username, port]))
  if (!found.data) {
    return (
      <>
        <ModalBody>{found.error ? <FormError message={problem(found.error.code)} /> : <p className="py-6 text-sm text-muted">{t('servers.testing')}</p>}</ModalBody>
        <ModalFooter>
          <Button onClick={onClose}>{t('common.close')}</Button>
        </ModalFooter>
      </>
    )
  }
  const now = found.data.fingerprint
  return (
    <Confirm
      body={t('servers.trust.body')}
      submit={t('servers.trust.submit')}
      submitting={t('servers.testing')}
      onClose={onClose}
      insist={insist}
      onConfirm={async (force) => {
        await call('serversUpdate', { path: { server: id }, body: { fingerprint: now, force } })
        toast.success(t('servers.trust.done', { name }))
        onDone()
      }}
    >
      <dl className="flex flex-col gap-3 text-[13px]">
        <div>
          <dt className="text-muted">{t('servers.trust.before')}</dt>
          <dd className="mt-0.5 text-ink">
            <Code>{fingerprint}</Code>
          </dd>
        </div>
        <div>
          <dt className="text-muted">{t('servers.trust.now')}</dt>
          <dd className="mt-0.5 font-medium text-ink">
            <Code>{now}</Code>
          </dd>
        </div>
      </dl>
    </Confirm>
  )
}

/** Asks before the panel forgets a server. */
export function DeleteServer({ server, onClose, onDone }: DialogProps) {
  const { t } = useI18n()
  const toast = useToast()
  const insist = useInsist(t('servers.delete.submitAnyway'))
  return (
    <Confirm
      insist={insist}
      body={
        <>
          <p>{t('servers.delete.body')}</p>
          <p className="mt-2">{t('servers.delete.line', { user: server.connection?.username ?? '' })}</p>
        </>
      }
      submit={t('servers.delete.submit')}
      submitting={t('common.deleting')}
      onClose={onClose}
      onConfirm={async (force) => {
        await call('serversDelete', { path: { server: server.id }, query: { force } })
        toast.success(t('servers.delete.done', { name: server.name }))
        onDone()
      }}
    />
  )
}
