import { useState, type FormEvent } from 'react'
import { call } from '../api/client.ts'
import { alertKinds, type NotificationChannel, type NotificationChannelDraft, type NotificationSettings, type TelegramChat, type User } from '../api/schema.ts'
import { CheckIcon } from '../components/icons.tsx'
import { Button } from '../components/ui/Button.tsx'
import { CheckField, FormError, PasswordField, SelectField, TextField } from '../components/ui/Field.tsx'
import { ModalBody, ModalFooter } from '../components/ui/Modal.tsx'
import { useToast } from '../components/ui/Toast.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { localeNames, locales } from '../i18n/messages.ts'
import { cx } from '../lib/cx.ts'
import { formErrors, noErrors } from '../lib/formErrors.ts'
import { useServers } from '../servers/ServersProvider.tsx'
import { useSession } from '../session/SessionProvider.tsx'
import { addressesOf, channelKinds, hasEmail, usualPorts, type ChannelKind, type Security } from './channels.ts'

const fields = ['name', 'kinds', 'servers', 'host', 'port', 'username', 'security', 'from', 'to', 'users', 'chat', 'url', 'secret'] as const

interface FormProps {
  /** The way to notify to change. Without it, the form adds one. */
  channel?: NotificationChannel
  /** The users of the panel, who can receive an email. */
  people: readonly User[]
  onClose: () => void
  onDone: () => void
}

/** A group of choices with yes or no, as the servers of a way to notify. */
function Picks<Value extends string | number>({ label, error, options, chosen, onChange }: { label: string; error: string | undefined; options: readonly { value: Value; label: string }[]; chosen: readonly Value[]; onChange: (chosen: Value[]) => void }) {
  return (
    <fieldset className="ml-7 flex flex-col gap-2">
      <legend className="sr-only">{label}</legend>
      {options.map((option) => (
        <CheckField
          key={option.value}
          label={option.label}
          checked={chosen.includes(option.value)}
          onChange={(event) => onChange(event.target.checked ? [...chosen, option.value] : chosen.filter((value) => value !== option.value))}
        />
      ))}
      {error && <p className="text-[13px] text-danger">{error}</p>}
    </fieldset>
  )
}

/** Adds a way to notify, or changes one. */
export function ChannelForm({ channel, people, onClose, onDone }: FormProps) {
  const i18n = useI18n()
  const { t } = i18n
  const toast = useToast()
  const { list, several, nameOf } = useServers()
  const before: NotificationSettings = channel?.settings ?? {}
  const [kind, setKind] = useState<ChannelKind>(channel?.kind ?? 'email')
  const [name, setName] = useState<string | undefined>(channel?.name)
  const [enabled, setEnabled] = useState(channel?.enabled ?? true)
  const [language, setLanguage] = useState(channel?.language ?? i18n.locale)
  const [host, setHost] = useState(before.host ?? '')
  const [security, setSecurity] = useState<Security>(before.security || 'starttls')
  // The port follows the protection until somebody writes one, and the sender follows the user.
  const [port, setPort] = useState<string | undefined>(before.port ? String(before.port) : undefined)
  const [username, setUsername] = useState(before.username ?? '')
  const [from, setFrom] = useState<string | undefined>(before.from)
  const [to, setTo] = useState((before.to ?? []).join(', '))
  // Whoever adds an email usually wants to receive it.
  const { session } = useSession()
  const [users, setUsers] = useState<number[]>(channel ? (before.users ?? []) : session && hasEmail(session.user) ? [session.user.id] : [])
  const [chat, setChat] = useState(before.chat ?? '')
  const [chatTitle, setChatTitle] = useState(before.chatTitle ?? '')
  const [chats, setChats] = useState<{ bot: string; found: readonly TelegramChat[] }>()
  const [url, setUrl] = useState(before.url ?? '')
  const [signed, setSigned] = useState(before.signed ?? false)
  const [secret, setSecret] = useState('')
  const [allKinds, setAllKinds] = useState((channel?.kinds.length ?? 0) === 0)
  const [kinds, setKinds] = useState<string[]>(channel?.kinds ?? [])
  const [allServers, setAllServers] = useState(channel?.allServers ?? true)
  const [servers, setServers] = useState<number[]>(channel?.servers ?? [])
  const [busy, setBusy] = useState<'chats' | 'test' | 'save'>()
  const [sent, setSent] = useState(false)
  const [errors, setErrors] = useState(noErrors)

  const plain = { autoComplete: 'off', autoCapitalize: 'none', spellCheck: false } as const
  const suggested = t(`notifications.kinds.${kind}`)
  const sender = from ?? (username.includes('@') ? username : '')
  // A secret that the way to notify has stays, so its field can be empty.
  const keeps = channel?.hasSecret === true

  const settings: NotificationSettings =
    kind === 'email'
      ? { host: host.trim(), port: Number(port ?? usualPorts[security]) || 0, security, username: username.trim(), from: sender.trim(), to: addressesOf(to), users }
      : kind === 'telegram'
        ? { chat: chat.trim(), chatTitle: chatTitle.trim() }
        : { url: url.trim(), signed }
  const draft: NotificationChannelDraft = {
    name: (name ?? suggested).trim(),
    kind,
    enabled,
    language,
    kinds: allKinds ? [] : kinds,
    allServers,
    servers: allServers ? [] : servers,
    settings,
    ...(secret !== '' && { secret }),
  }

  const run = async (what: 'chats' | 'test' | 'save', action: () => Promise<void>) => {
    setErrors(noErrors)
    setSent(false)
    if (what !== 'chats' && !allKinds && kinds.length === 0) {
      setErrors({ form: undefined, fields: { kinds: i18n.fieldProblem('channelKinds', 'required') } })
      return
    }
    // Without its user, nobody would use the password.
    if (kind === 'email' && secret !== '' && username.trim() === '') {
      setErrors({ form: undefined, fields: { username: i18n.fieldProblem('channelUsername', 'required') } })
      return
    }
    setBusy(what)
    try {
      await action()
    } catch (error) {
      // These fields have texts of their own.
      setErrors(formErrors(error, fields, { problem: i18n.problem, fieldProblem: (field, code) => i18n.fieldProblem(`channel${field.charAt(0).toUpperCase()}${field.slice(1)}`, code) }))
    }
    setBusy(undefined)
  }
  const save = (event: FormEvent) => {
    event.preventDefault()
    void run('save', async () => {
      const saved = channel ? await call('notificationsUpdate', { path: { id: channel.id }, body: draft }) : await call('notificationsCreate', { body: draft })
      toast.success(t(channel ? 'notifications.updated' : 'notifications.added', { name: saved.name }))
      onDone()
      onClose()
    })
  }
  const test = () =>
    run('test', async () => {
      await call('notificationsTry', { body: { ...draft, ...(channel && { id: channel.id }) } })
      setSent(true)
    })
  const search = () =>
    run('chats', async () => {
      const { bot, chats: found } = await call('notificationsTelegramChats', { body: { ...(channel && { id: channel.id }), ...(secret !== '' && { secret }) } })
      setChats({ bot, found })
      const only = found.length === 1 ? found[0] : undefined
      if (only) {
        setChat(only.id)
        setChatTitle(only.title)
      }
    })

  return (
    <form onSubmit={save} noValidate>
      <ModalBody>
        <FormError message={errors.form} detail={errors.detail} />
        {!channel && (
          <SelectField
            label={t('notifications.form.kind')}
            value={kind}
            onChange={(value) => {
              setKind(value)
              setSecret('')
              setSent(false)
              setErrors(noErrors)
            }}
            options={channelKinds.map((value) => ({ value, label: t(`notifications.kinds.${value}`) }))}
            data-autofocus
          />
        )}

        {kind === 'email' && (
          <>
            <div className="grid grid-cols-[minmax(0,1fr)_6rem] items-start gap-3">
              <TextField label={t('notifications.form.host')} name="host" value={host} onChange={(event) => setHost(event.target.value)} error={errors.fields.host} placeholder="smtp.example.com" inputMode="url" {...plain} />
              <TextField label={t('notifications.form.port')} name="port" value={port ?? String(usualPorts[security])} onChange={(event) => setPort(event.target.value)} error={errors.fields.port} inputMode="numeric" {...plain} />
            </div>
            <SelectField
              label={t('notifications.form.security')}
              value={security}
              onChange={(value) => {
                setSecurity(value)
                setPort(undefined)
              }}
              options={(['starttls', 'tls', 'none'] as const).map((value) => ({ value, label: t(`notifications.form.securities.${value}`) }))}
              error={errors.fields.security}
              help={security === 'none' ? t('notifications.form.notSecure') : undefined}
            />
            <TextField label={t('notifications.form.username')} name="username" value={username} onChange={(event) => setUsername(event.target.value)} error={errors.fields.username} placeholder="panel@example.com" {...plain} optional />
            <PasswordField
              label={t('notifications.form.password')}
              name="secret"
              value={secret}
              onChange={(event) => setSecret(event.target.value)}
              error={errors.fields.secret}
              help={t(keeps ? 'notifications.form.keep' : 'notifications.form.passwordHelp')}
              autoComplete="new-password"
              optional={keeps || username.trim() === ''}
            />
            <TextField label={t('notifications.form.from')} name="from" value={sender} onChange={(event) => setFrom(event.target.value)} error={errors.fields.from} placeholder="panel@example.com" inputMode="email" {...plain} />
            {people.length > 0 && (
              <fieldset className="flex flex-col gap-2">
                <legend className="mb-2 text-[13px] font-medium text-ink">{t('notifications.form.users')}</legend>
                <div className="flex max-h-48 flex-col gap-2 overflow-y-auto rounded-lg border border-line p-3">
                  {people.map((user) => (
                    <CheckField
                      key={user.id}
                      label={user.displayName || user.email}
                      help={hasEmail(user) ? (user.displayName === '' ? undefined : user.email) : t('users.noEmail')}
                      checked={users.includes(user.id)}
                      disabled={!hasEmail(user) && !users.includes(user.id)}
                      onChange={(event) => setUsers(event.target.checked ? [...users, user.id] : users.filter((id) => id !== user.id))}
                    />
                  ))}
                </div>
                <p className={cx('text-[13px]', errors.fields.users ? 'text-danger' : 'text-muted')}>{errors.fields.users ?? t('notifications.form.usersHelp')}</p>
              </fieldset>
            )}
            <TextField label={t('notifications.form.to')} name="to" value={to} onChange={(event) => setTo(event.target.value)} error={errors.fields.to} help={t('notifications.form.toHelp')} placeholder="ana@example.com, luis@example.com" inputMode="email" {...plain} optional={users.length > 0} />
          </>
        )}

        {kind === 'telegram' && (
          <>
            <ol className="flex list-decimal flex-col gap-1 rounded-lg bg-raised py-3 pr-4 pl-8 text-[13px] text-muted">
              <li>{t('notifications.telegram.create')}</li>
              <li>{t('notifications.telegram.write')}</li>
              <li>{t('notifications.telegram.find')}</li>
            </ol>
            <PasswordField
              label={t('notifications.form.token')}
              name="secret"
              value={secret}
              onChange={(event) => {
                setSecret(event.target.value)
                setChats(undefined)
              }}
              error={errors.fields.secret}
              help={keeps ? t('notifications.form.keep') : undefined}
              placeholder="123456789:AA…"
              autoComplete="new-password"
              optional={keeps}
            />
            <div className="flex flex-col gap-3">
              <TextField
                label={t('notifications.form.chat')}
                name="chat"
                value={chat}
                onChange={(event) => {
                  setChat(event.target.value)
                  setChatTitle('')
                }}
                error={errors.fields.chat}
                help={chatTitle !== '' ? chatTitle : t('notifications.form.chatHelp')}
                placeholder="-1001234567890"
                {...plain}
              />
              <Button size="sm" className="self-start" onClick={() => void search()} disabled={busy !== undefined || (secret === '' && !keeps)}>
                {t(busy === 'chats' ? 'notifications.telegram.searching' : 'notifications.telegram.search')}
              </Button>
              <div role="status">
                {chats && (chats.found.length === 0 ? (
                  <p className="text-[13px] text-muted">{t('notifications.telegram.nobody', { bot: chats.bot })}</p>
                ) : (
                  <ul aria-label={t('notifications.telegram.found')} className="flex flex-col gap-1.5">
                    {chats.found.map((one) => (
                      <li key={one.id}>
                        <button
                          type="button"
                          aria-pressed={one.id === chat}
                          onClick={() => {
                            setChat(one.id)
                            setChatTitle(one.title)
                          }}
                          className={cx('flex w-full cursor-pointer items-center gap-2 rounded-lg border px-3 py-2 text-left text-[13px] transition-colors hover:bg-raised', one.id === chat ? 'border-accent text-ink' : 'border-line text-muted')}
                        >
                          <span className="min-w-0 flex-1 truncate font-medium text-ink">{one.title}</span>
                          <span className="shrink-0">{t(one.kind === 'private' ? 'notifications.telegram.person' : one.kind === 'channel' ? 'notifications.telegram.channel' : 'notifications.telegram.group')}</span>
                          {one.id === chat && <CheckIcon className="size-4 shrink-0 text-accent" />}
                        </button>
                      </li>
                    ))}
                  </ul>
                ))}
              </div>
            </div>
          </>
        )}

        {kind === 'webhook' && (
          <>
            <TextField label={t('notifications.form.url')} name="url" value={url} onChange={(event) => setUrl(event.target.value)} error={errors.fields.url} help={t('notifications.form.urlHelp')} placeholder="https://example.com/alerts" inputMode="url" {...plain} />
            <CheckField label={t('notifications.form.signed')} help={t('notifications.form.signedHelp')} checked={signed} onChange={(event) => setSigned(event.target.checked)} />
            {signed && (
              <PasswordField
                label={t('notifications.form.key')}
                name="secret"
                value={secret}
                onChange={(event) => setSecret(event.target.value)}
                error={errors.fields.secret}
                help={keeps ? t('notifications.form.keep') : undefined}
                autoComplete="new-password"
                optional={keeps}
              />
            )}
          </>
        )}

        <TextField label={t('notifications.form.name')} name="name" value={name ?? suggested} onChange={(event) => setName(event.target.value)} error={errors.fields.name} maxLength={64} autoComplete="off" />
        <SelectField label={t('notifications.form.language')} value={language} onChange={setLanguage} options={locales.map((value) => ({ value, label: localeNames[value] }))} />
        <div className="flex flex-col gap-3">
          <CheckField label={t('notifications.form.allKinds')} checked={allKinds} onChange={(event) => setAllKinds(event.target.checked)} />
          {!allKinds && <Picks label={t('notifications.form.kinds')} error={errors.fields.kinds} options={alertKinds.map((value) => ({ value: value as string, label: t(`alerts.names.${value}`) }))} chosen={kinds} onChange={setKinds} />}
          {several && <CheckField label={t('notifications.form.allServers')} checked={allServers} onChange={(event) => setAllServers(event.target.checked)} />}
          {several && !allServers && <Picks label={t('nav.servers')} error={errors.fields.servers} options={list.map((server) => ({ value: server.id, label: nameOf(server) }))} chosen={servers} onChange={setServers} />}
          <CheckField label={t('notifications.form.enabled')} checked={enabled} onChange={(event) => setEnabled(event.target.checked)} />
        </div>
        <div role="status">
          {sent && (
            <p className="flex items-center gap-2 rounded-lg bg-ok-soft px-3.5 py-3 text-[13px] font-medium text-ok">
              <CheckIcon className="size-4 shrink-0" />
              {t('notifications.form.sent')}
            </p>
          )}
        </div>
      </ModalBody>
      <ModalFooter>
        <Button onClick={() => void test()} disabled={busy !== undefined} className="sm:mr-auto">
          {t(busy === 'test' ? 'notifications.form.sending' : 'notifications.test')}
        </Button>
        <Button onClick={onClose}>{t('common.cancel')}</Button>
        <Button type="submit" variant="primary" disabled={busy !== undefined}>
          {t(busy === 'save' ? 'common.saving' : channel ? 'common.save' : 'notifications.addSubmit')}
        </Button>
      </ModalFooter>
    </form>
  )
}
