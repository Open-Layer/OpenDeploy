import { useCallback, useState, type FormEvent } from 'react'
import { TokensOfUser } from '../access/Tokens.tsx'
import { call } from '../api/client.ts'
import { useQuery } from '../api/query.ts'
import type { AccessModel, Permission, User } from '../api/schema.ts'
import { ApiIcon, CheckIcon, KeyIcon, MoreIcon, PencilIcon, PlusIcon, ShieldIcon, TrashIcon } from '../components/icons.tsx'
import { PageHeader } from '../components/layout/AppShell.tsx'
import { Avatar } from '../components/ui/Avatar.tsx'
import { Badge } from '../components/ui/Badge.tsx'
import { Button } from '../components/ui/Button.tsx'
import { Card } from '../components/ui/Card.tsx'
import { Confirm } from '../components/ui/Confirm.tsx'
import { CheckField, FormError, PasswordField, TextField } from '../components/ui/Field.tsx'
import { ActionMenu } from '../components/ui/Menu.tsx'
import { Modal, ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { CardSkeleton, LoadError } from '../components/ui/Notice.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { formatDateTime } from '../lib/format.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { usePageTitle } from '../lib/usePageTitle.ts'
import { AccessFields, RoleBadges } from '../servers/Access.tsx'
import { accessOf, bodyOf, sameAccess, type Access } from '../servers/roles.ts'
import { useServers } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'

/** The permissions of what only the API has. */
const withoutPage: ReadonlySet<string> = new Set<Permission>(['domains.manage', 'templates.manage'])

/** The name that the panel shows for a user. */
function nameOf(user: User): string {
  return user.displayName || user.email
}

type Dialog = { kind: 'create' } | { kind: 'edit' | 'password' | 'tokens' | 'second' | 'delete'; user: User }

interface DialogProps {
  onClose: () => void
  /** Called after the change worked, to load the users again. */
  onDone: () => void
}

function CreateDialog({ onClose, onDone }: DialogProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { list, several } = useServers()
  const [email, setEmail] = useState('')
  const [displayName, setDisplayName] = useState('')
  // Somebody new only looks. With several servers, the person chooses where.
  const [access, setAccess] = useState<Access>(() => ({ admin: false, roles: several || !list[0] ? {} : { [list[0].id]: 'viewer' } }))
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      const created = await call('usersCreate', { body: { email, displayName, password, ...bodyOf(access) } })
      toast.success(t('users.created', { name: nameOf(created) }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['email', 'displayName', 'roles', 'password'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} />
        <TextField
          label={t('users.email')}
          name="email"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={errors.fields.email}
          autoComplete="off"
          inputMode="email"
          autoCapitalize="none"
          spellCheck={false}
          placeholder="ana@example.com"
          data-autofocus
        />
        <TextField
          label={t('users.displayName')}
          name="displayName"
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          error={errors.fields.displayName}
          autoComplete="off"
          optional
        />
        <AccessFields value={access} onChange={setAccess} error={errors.fields.roles} help={undefined} disabled={false} />
        <PasswordField
          label={t('users.password')}
          name="password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={errors.fields.password}
          help={t('users.passwordHelp')}
          autoComplete="new-password"
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t('users.createSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function EditDialog({ user, self, onClose, onDone }: DialogProps & { user: User; self: boolean }) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const [email, setEmail] = useState(user.email)
  const [displayName, setDisplayName] = useState(user.displayName)
  const [access, setAccess] = useState(() => accessOf(user))
  const [enabled, setEnabled] = useState(!user.disabled)
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      // Only what changed is sent: nobody can change its own role or state,
      // and sending them back as they are would be refused for no reason.
      const updated = await call('usersUpdate', {
        path: { id: user.id },
        body: {
          ...(email.trim() !== user.email && { email }),
          ...(displayName !== user.displayName && { displayName }),
          ...(!sameAccess(access, accessOf(user)) && bodyOf(access)),
          ...(enabled === user.disabled && { disabled: !enabled }),
        },
      })
      toast.success(t('users.updated', { name: nameOf(updated) }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['email', 'displayName', 'roles'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <FormError message={errors.form} />
        <TextField
          label={t('users.displayName')}
          name="displayName"
          value={displayName}
          onChange={(event) => setDisplayName(event.target.value)}
          error={errors.fields.displayName}
          autoComplete="off"
          optional
          data-autofocus
        />
        <TextField
          label={t('users.email')}
          name="email"
          value={email}
          onChange={(event) => setEmail(event.target.value)}
          error={errors.fields.email}
          help={t('users.emailHelp')}
          placeholder="ana@example.com"
          autoComplete="off"
          inputMode="email"
          autoCapitalize="none"
          spellCheck={false}
        />
        <AccessFields
          value={access}
          onChange={setAccess}
          error={errors.fields.roles}
          disabled={self}
          help={self ? i18n.problem('user.self_change') : undefined}
        />
        <CheckField
          label={t('users.state')}
          help={t('users.stateHelp')}
          name="enabled"
          checked={enabled}
          onChange={(event) => setEnabled(event.target.checked)}
          disabled={self}
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t('common.save')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function PasswordDialog({ user, onClose, onDone }: DialogProps & { user: User }) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const [password, setPassword] = useState('')
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const submit = async (event: FormEvent) => {
    event.preventDefault()
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('usersSetPassword', { path: { id: user.id }, body: { password } })
      toast.success(t('users.passwordSet', { name: nameOf(user) }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, ['password'], i18n))
      setBusy(false)
    }
  }

  return (
    <form onSubmit={submit} noValidate>
      <ModalBody>
        <p className="text-sm text-muted">{t('users.passwordBody')}</p>
        <FormError message={errors.form} />
        <PasswordField
          label={t('users.password')}
          name="password"
          value={password}
          onChange={(event) => setPassword(event.target.value)}
          error={errors.fields.password}
          help={t('users.passwordHelp')}
          autoComplete="new-password"
          data-autofocus
        />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy}>
          {busy ? t('common.saving') : t('users.passwordSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}

function DeleteDialog({ user, onClose, onDone }: DialogProps & { user: User }) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const [busy, setBusy] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const remove = async () => {
    setBusy(true)
    setErrors(noErrors)
    try {
      await call('usersDelete', { path: { id: user.id } })
      toast.success(t('users.deleted', { name: nameOf(user) }))
      onDone()
      onClose()
    } catch (error) {
      setErrors(formErrors(error, [], i18n))
      setBusy(false)
    }
  }

  return (
    <>
      <ModalBody>
        <p className="text-sm text-muted">{t('users.deleteBody')}</p>
        <FormError message={errors.form} />
      </ModalBody>
      <ModalFooter>
        <Button onClick={onClose} data-autofocus>
          {t('common.cancel')}
        </Button>
        <Button variant="danger" onClick={remove} disabled={busy}>
          {t('users.deleteSubmit')}
        </Button>
      </ModalFooter>
    </>
  )
}

interface UserCardProps {
  user: User
  self: boolean
  onAction: (dialog: Dialog) => void
}

function UserCard({ user, self, onAction }: UserCardProps) {
  const { t, locale } = useI18n()
  const name = nameOf(user)
  return (
    <Card className="flex flex-col gap-4 p-5">
      <div className="flex items-start gap-3">
        <Avatar displayName={user.displayName} email={user.email} className="size-10" />
        <div className="min-w-0 flex-1">
          <h2 className="flex items-center gap-2 text-sm font-semibold text-ink">
            <span className="truncate">{name}</span>
            {self && <Badge>{t('users.you')}</Badge>}
          </h2>
          <p className="truncate text-xs text-muted">{user.email}</p>
        </div>
        <ActionMenu
          label={t('users.actions', { name })}
          actions={[
            { label: t('users.edit'), icon: <PencilIcon className="size-4" />, onSelect: () => onAction({ kind: 'edit', user }) },
            { label: t('users.setPassword'), icon: <KeyIcon className="size-4" />, onSelect: () => onAction({ kind: 'password', user }) },
            ...(user.tokens > 0 ? [{ label: t('users.tokens'), icon: <ApiIcon className="size-4" />, onSelect: () => onAction({ kind: 'tokens', user }) }] : []),
            // Each one turns off its own in the settings, with a code.
            ...(user.secondFactor && !self
              ? [{ label: t('users.second'), icon: <ShieldIcon className="size-4" />, onSelect: () => onAction({ kind: 'second', user }) }]
              : []),
            ...(self
              ? []
              : [
                  {
                    label: t('users.delete'),
                    icon: <TrashIcon className="size-4" />,
                    danger: true,
                    onSelect: () => onAction({ kind: 'delete', user }),
                  },
                ]),
          ]}
        >
          <MoreIcon />
        </ActionMenu>
      </div>
      <div className="flex flex-wrap items-center gap-2">
        <RoleBadges user={user} />
        {user.disabled && <Badge tone="warn">{t('users.disabled')}</Badge>}
        {!user.email.includes('@') && <Badge tone="warn">{t('users.noEmail')}</Badge>}
        {user.secondFactor && <Badge>{t('users.secondFactor')}</Badge>}
        {user.tokens > 0 && <Badge>{t('users.tokenCount', { count: user.tokens })}</Badge>}
      </div>
      <p className="text-xs text-muted">
        {user.lastLoginAt ? t('users.lastLogin', { when: formatDateTime(locale, user.lastLoginAt) }) : t('users.neverLoggedIn')}
      </p>
    </Card>
  )
}

/** The table of what each role can do. */
function AccessCard({ model }: { model: AccessModel }) {
  const { t, permission } = useI18n()
  return (
    <Card className="mt-8 overflow-hidden">
      <div className="px-5 pt-5">
        <h2 className="text-sm font-semibold text-ink">{t('users.accessTitle')}</h2>
        <p className="mt-1 text-sm text-muted">{t('users.accessSubtitle')}</p>
      </div>
      {/* "relative" keeps the texts for screen readers inside the part that scrolls. Without it they widen the page. */}
      <div className="relative mt-4 overflow-x-auto">
        <table className="w-full min-w-[34rem] border-collapse text-left text-sm">
          <thead>
            <tr className="border-y border-line bg-raised text-sm text-muted">
              <th scope="col" className="px-5 py-2.5 font-medium">
                {t('users.permission')}
              </th>
              {model.roles.map((role) => (
                <th key={role.name} scope="col" className="px-3 py-2.5 text-center font-medium">
                  {t(`roles.${role.name}`)}
                </th>
              ))}
            </tr>
          </thead>
          <tbody>
            {model.permissions.filter((name) => !withoutPage.has(name)).map((name) => (
              <tr key={name} className="border-b border-line last:border-b-0">
                <th scope="row" className="px-5 py-2.5 font-normal text-ink">
                  {permission(name)}
                </th>
                {model.roles.map((role) => {
                  const allowed = role.permissions.includes(name)
                  return (
                    <td key={role.name} className="px-3 py-2.5 text-center">
                      {allowed ? <CheckIcon className="inline size-[18px] text-ok" /> : <span aria-hidden="true" className="text-faint">–</span>}
                      <span className="sr-only">{t(allowed ? 'users.allowed' : 'users.denied')}</span>
                    </td>
                  )
                })}
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  )
}

/** The users of the panel and the roles, for administrators. */
export function UsersPage() {
  const { t } = useI18n()
  const { session } = useSession()
  usePageTitle(t('users.title'))
  const users = useQuery(useCallback(() => call('usersList'), []))
  const access = useQuery(useCallback(() => call('rolesList'), []))
  const [dialog, setDialog] = useState<Dialog>()
  const close = () => setDialog(undefined)

  const toast = useToast()

  const titles = {
    create: t('users.createTitle'),
    edit: dialog && 'user' in dialog ? t('users.editTitle', { name: nameOf(dialog.user) }) : '',
    password: dialog && 'user' in dialog ? t('users.passwordTitle', { name: nameOf(dialog.user) }) : '',
    tokens: dialog && 'user' in dialog ? t('users.tokensTitle', { name: nameOf(dialog.user) }) : '',
    second: dialog && 'user' in dialog ? t('users.secondTitle', { name: nameOf(dialog.user) }) : '',
    delete: dialog && 'user' in dialog ? t('users.deleteTitle', { name: nameOf(dialog.user) }) : '',
  }

  return (
    <>
      <PageHeader
        title={t('users.title')}
        actions={
          <Button variant="primary" onClick={() => setDialog({ kind: 'create' })}>
            <PlusIcon className="size-[18px]" />
            {t('users.create')}
          </Button>
        }
      />

      {users.error && !users.data && <LoadError error={users.error} onRetry={users.reload} />}
      <ul className="grid grid-cols-1 gap-4 sm:grid-cols-2 xl:grid-cols-3">
        {users.loading && [1, 2, 3].map((key) => <li key={key}><CardSkeleton /></li>)}
        {users.data?.map((user) => (
          <li key={user.id}>
            <UserCard user={user} self={user.id === session?.user.id} onAction={setDialog} />
          </li>
        ))}
      </ul>

      {access.data && <AccessCard model={access.data} />}

      <Modal open={dialog !== undefined} onClose={close} title={dialog ? titles[dialog.kind] : ''}>
        {dialog?.kind === 'create' && <CreateDialog onClose={close} onDone={users.reload} />}
        {dialog?.kind === 'edit' && (
          <EditDialog user={dialog.user} self={dialog.user.id === session?.user.id} onClose={close} onDone={users.reload} />
        )}
        {dialog?.kind === 'password' && <PasswordDialog user={dialog.user} onClose={close} onDone={users.reload} />}
        {dialog?.kind === 'tokens' && <TokensOfUser user={dialog.user} onClose={close} onDone={users.reload} />}
        {dialog?.kind === 'second' && (
          <Confirm
            body={t('users.secondBody')}
            submit={t('users.second')}
            submitting={t('common.saving')}
            onClose={close}
            onConfirm={async () => {
              await call('usersResetSecondFactor', { path: { id: dialog.user.id } })
              toast.success(t('users.secondDone', { name: nameOf(dialog.user) }))
              users.reload()
            }}
          />
        )}
        {dialog?.kind === 'delete' && <DeleteDialog user={dialog.user} onClose={close} onDone={users.reload} />}
      </Modal>
    </>
  )
}
