import { useCallback, useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { GitAccount } from '../api/schema.ts'
import { GitIcon, PencilIcon, PlusIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError, Notice } from '../components/ui/Notice.tsx'
import { ResourceCard } from '../components/ui/Resource.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { kindNames, publicServers, tokenPage, wideTokenPage, type GitKind } from '../git/providers.ts'
import { RepositoryList } from '../git/RepositoryList.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { useServers } from '../servers/ServersProvider.tsx'

const custom = 'custom'

const fields = ['name', 'address', 'token'] as const

interface FormProps {
  /** The account to change. Without it, the form adds one. */
  account?: GitAccount
  onClose: () => void
  onDone: () => void
}

function AccountForm({ account, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const [server, setServer] = useState<string>(publicServers[0].address)
  const [ownKind, setOwnKind] = useState<GitKind>('gitlab')
  const [address, setAddress] = useState('')
  // The name follows the server until somebody writes one.
  const [name, setName] = useState<string | undefined>(account?.name)
  const [token, setToken] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const known = publicServers.find((item) => item.address === server)
  const kind = account?.kind ?? known?.kind ?? ownKind
  const where = account?.address ?? known?.address ?? address.trim().replace(/\/+$/, '')
  const suggested = known?.name ?? where.replace(/^https?:\/\//, '')
  // The person has a complete address only at the end of writing it.
  const complete = /^https?:\/\/[^\s/]+/.test(where)
  const page = complete ? tokenPage(kind, where) : undefined
  const widePage = complete ? wideTokenPage(kind, where) : undefined

  const save = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    const chosen = (name ?? suggested).trim()
    try {
      const saved = account
        ? await call('gitAccountsUpdate', { path: { id: account.id }, body: { name: chosen, ...(token !== '' && { token }) } })
        : await call('gitAccountsCreate', { body: { name: chosen, kind, address: where, token } })
      toast.success(t(account ? 'git.accounts.updated' : 'git.accounts.added', { name: saved.name }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, fields, i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={(event) => void save(event)} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {!account && (
          <SelectField
            label={t('git.accounts.provider')}
            value={server}
            onChange={setServer}
            options={[...publicServers.map((item) => ({ value: item.address as string, label: item.name as string })), { value: custom, label: t('git.accounts.custom') }]}
            data-autofocus
          />
        )}
        {!account && !known && (
          <>
            <SelectField
              label={t('git.accounts.kind')}
              value={ownKind}
              onChange={setOwnKind}
              options={[
                { value: 'gitlab', label: kindNames.gitlab },
                { value: 'gitea', label: t('git.accounts.gitea') },
                { value: 'github', label: 'GitHub Enterprise' },
              ]}
            />
            <TextField
              label={t('git.accounts.address')}
              name="address"
              value={address}
              onChange={(event) => setAddress(event.target.value)}
              error={errors.fields.address && i18n.fieldProblem('gitAddress', 'invalid_format')}
              placeholder="https://git.example.com"
              inputMode="url"
              autoComplete="off"
              autoCapitalize="none"
              spellCheck={false}
            />
          </>
        )}
        <PasswordField
          label={t('git.accounts.token')}
          name="token"
          value={token}
          onChange={(event) => setToken(event.target.value)}
          error={errors.fields.token}
          help={account && !account.unreadable && account.login !== '' ? t('git.accounts.tokenKeep') : t('git.accounts.tokenHelp')}
          autoComplete="new-password"
          optional={account !== undefined}
        />
        <div className="flex flex-col gap-2 rounded-lg bg-raised px-4 py-3 text-[13px] text-muted">
          <p>{t(`git.accounts.needs.${kind}`)}</p>
          {page && (
            <p>
              <a href={page} target="_blank" rel="noreferrer" className="rounded font-medium text-accent hover:underline">
                {t('git.accounts.create')}
              </a>
            </p>
          )}
          {widePage && (
            <p>
              <a href={widePage} target="_blank" rel="noreferrer" className="rounded font-medium text-accent hover:underline">
                {t('git.accounts.createWide')}
              </a>
            </p>
          )}
        </div>
        <TextField label={t('git.accounts.name')} name="name" value={name ?? suggested} onChange={(event) => setName(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {t(busy ? 'git.accounts.checking' : account ? 'common.save' : 'git.accounts.addSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

type Dialog = { kind: 'add' } | { kind: 'repositories' | 'edit' | 'delete'; account: GitAccount }

/** Whether an account can say which repositories it reaches. Without its token, there is only something to write. */
const canList = (account: GitAccount) => account.login !== '' && !account.unreadable

/** The accounts that the panel enters the servers of repositories with. */
export function GitPage() {
  const { t } = useI18n()
  const toast = useToast()
  const { current } = useServers()
  usePageTitle(t('git.accounts.title'))
  const list = useQuery(useCallback(() => call('gitAccountsList'), []))
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)
  const all = list.data ?? []
  const add = (
    <Button variant="primary" onClick={() => setDialog({ kind: 'add' })}>
      <PlusIcon className="size-[18px]" />
      {t('git.accounts.add')}
    </Button>
  )

  return (
    <>
      <PageHeader title={t('git.accounts.title')} subtitle={t('git.accounts.subtitle')} actions={all.length > 0 && add} />
      {list.error && !list.data ? (
        <LoadError error={list.error} onRetry={list.reload} />
      ) : list.loading ? (
        <div className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          <CardSkeleton />
        </div>
      ) : all.length === 0 ? (
        <Notice icon={<GitIcon />} title={t('git.accounts.empty.title')} body={t('git.accounts.empty.body')}>
          <div className="mt-1">{add}</div>
        </Notice>
      ) : (
        <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
          {all.map((account) => (
            <li key={account.id}>
              <ResourceCard
                name={account.name}
                detail={account.address.replace(/^https:\/\//, '')}
                onOpen={() => setDialog({ kind: canList(account) ? 'repositories' : 'edit', account })}
                actions={[
                  ...(canList(account) ? [{ label: t('git.fields.repositories'), icon: <GitIcon className="size-4" />, onSelect: () => setDialog({ kind: 'repositories', account }) }] : []),
                  { label: t('common.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => setDialog({ kind: 'edit', account }) },
                  { label: t('common.delete'), icon: <TrashIcon className="size-4" />, danger: true, onSelect: () => setDialog({ kind: 'delete', account }) },
                ]}
                badges={
                  <>
                    <Badge>{kindNames[account.kind]}</Badge>
                    {account.unreadable && <Badge tone="danger">{t('git.accounts.unreadable')}</Badge>}
                  </>
                }
              >
                <p>{account.login === '' ? t('git.accounts.noToken') : t('git.accounts.withUser', { name: account.login })}</p>
                {account.unreadable && <p>{t('git.accounts.unreadableBody')}</p>}
              </ResourceCard>
            </li>
          ))}
        </ul>
      )}
      <Modal
        open={dialog !== undefined}
        onClose={close}
        title={
          dialog === undefined
            ? ''
            : dialog.kind === 'add'
              ? t('git.accounts.add')
              : dialog.kind === 'repositories'
                ? t('git.accounts.repositoriesOf', { name: dialog.account.name })
                : t(dialog.kind === 'edit' ? 'git.accounts.editTitle' : 'git.accounts.delete.title', { name: dialog.account.name })
        }
        size={dialog?.kind === 'repositories' ? 'lg' : 'md'}
      >
        {dialog?.kind === 'add' && <AccountForm onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'repositories' && current && (
          <>
            <ModalBody>
              <RepositoryList server={current.id} account={dialog.account} />
            </ModalBody>
            <ModalFooter>
              <Button onClick={() => setDialog({ kind: 'edit', account: dialog.account })}>{t('git.accounts.edit')}</Button>
              <Button variant="primary" onClick={close}>
                {t('common.close')}
              </Button>
            </ModalFooter>
          </>
        )}
        {dialog?.kind === 'edit' && <AccountForm account={dialog.account} onClose={close} onDone={list.reload} />}
        {dialog?.kind === 'delete' && (
          <Confirm
            body={t('git.accounts.delete.body')}
            submit={t('git.accounts.delete.submit')}
            submitting={t('common.deleting')}
            onClose={close}
            onConfirm={async () => {
              await call('gitAccountsDelete', { path: { id: dialog.account.id } })
              toast.success(t('git.accounts.delete.done', { name: dialog.account.name }))
              list.reload()
            }}
          />
        )}
      </Modal>
    </>
  )
}
