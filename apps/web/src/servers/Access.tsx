import type { ServerRole, User } from '../api/schema.ts'
import { Badge } from '../components/ui/Badge.tsx'
import { SelectField } from '../components/ui/Field.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { withRole, type Access } from './roles.ts'
import { useServers } from './ServersProvider.tsx'

interface AccessFieldsProps {
  value: Access
  onChange: (value: Access) => void
  error: string | undefined
  help: string | undefined
  disabled: boolean
}

/**
 * What a user can do. With one server it is one choice. With more, who is not
 * an administrator has a role on each one, or none.
 */
export function AccessFields({ value, onChange, error, help, disabled }: AccessFieldsProps) {
  const { t } = useI18n()
  const { list, several, nameOf } = useServers()
  const admin = { value: 'admin', label: t('roles.admin') } as const
  const ofServer = [
    { value: 'operator', label: t('roles.operator') },
    { value: 'viewer', label: t('roles.viewer') },
  ] as const
  const none = { value: '', label: t('users.noRole') } as const
  const only = list[0]

  if (!several && only) {
    const role = value.admin ? admin.value : (value.roles[only.id] ?? none.value)
    return (
      <SelectField<'admin' | ServerRole['role'] | ''>
        label={t('users.role')}
        name="role"
        value={role}
        onChange={(next) => onChange(next === 'admin' ? { ...value, admin: true } : withRole(value, only.id, next))}
        // A user can be without a role, after deleting the server that it had.
        options={[admin, ...ofServer, ...(role === '' ? [none] : [])]}
        error={error}
        help={help}
        disabled={disabled}
      />
    )
  }
  return (
    <>
      <SelectField<'admin' | 'servers'>
        label={t('users.role')}
        name="role"
        value={value.admin ? 'admin' : 'servers'}
        onChange={(next) => onChange({ ...value, admin: next === 'admin' })}
        options={[admin, { value: 'servers', label: t('users.byServer') }]}
        error={error}
        help={help}
        disabled={disabled}
      />
      {!value.admin && (
        <div className="grid grid-cols-1 gap-3 border-l-2 border-line pl-4">
          {list.map((server) => (
            <SelectField<ServerRole['role'] | ''>
              key={server.id}
              label={t('users.roleOn', { name: nameOf(server) })}
              value={value.roles[server.id] ?? ''}
              onChange={(next) => onChange(withRole(value, server.id, next))}
              options={[none, ...ofServer]}
              disabled={disabled}
            />
          ))}
        </div>
      )}
    </>
  )
}

/** What a user can do, in a few words. */
export function RoleBadges({ user, tone = 'neutral' }: { user: User; tone?: 'neutral' | 'info' }) {
  const { t } = useI18n()
  const { list, several, nameOf } = useServers()
  if (user.admin) {
    return <Badge tone={tone}>{t('roles.admin')}</Badge>
  }
  const shown = user.roles.flatMap(({ server, role }) => {
    const found = list.find(({ id }) => id === server)
    return found ? [{ server, text: several ? `${t(`roles.${role}`)} · ${nameOf(found)}` : t(`roles.${role}`) }] : []
  })
  if (shown.length === 0) {
    return <Badge tone="warn">{t('users.noServers')}</Badge>
  }
  return shown.map(({ server, text }) => (
    <Badge key={server} tone={tone}>
      {text}
    </Badge>
  ))
}
