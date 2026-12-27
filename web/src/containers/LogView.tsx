import { memo, useEffect, useMemo, useRef, useState } from 'react'
import type { LogLine } from '../api/schema.ts'
import { useStream } from '../api/useStream.ts'
import { DownloadIcon, TrashIcon } from '../components/icons.tsx'
import { IconButton } from '../components/ui/Button.tsx'
import { SearchField } from '../components/ui/Filters.tsx'
import { LiveBadge } from '../components/ui/LiveBadge.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { parseAnsi, stripAnsi } from '../lib/ansi.ts'
import { cx } from '../lib/cx.ts'
import { formatMoment } from '../lib/format.ts'

interface Row extends LogLine {
  key: number
}

/** How many lines the page keeps. The oldest ones go first. */
const kept = 5000
/** How many of the last lines it asks for. */
const tails = [100, 500, 2000, 5000] as const

interface LineProps {
  row: Row
  locale: string
  time: boolean
}

const Line = memo(function Line({ row, locale, time }: LineProps) {
  return (
    <div className={cx('flex gap-3 px-4 hover:bg-white/5', row.stream === 'stderr' && 'bg-term-error/10')}>
      {time && (
        <time dateTime={row.time} title={row.time} className="shrink-0 text-term-faint select-none">
          {formatMoment(locale, row.time)}
        </time>
      )}
      <span className="min-w-0 flex-1">
        {row.text === ''
          ? '\u00a0'
          : parseAnsi(row.text).map((part, index) => (
              <span key={index} className={part.className} style={{ color: part.color, backgroundColor: part.background }}>
                {part.text}
              </span>
            ))}
      </span>
    </div>
  )
})

interface LogViewProps {
  /** The identifier of the container. */
  id: string
  /** Its name, for the file of the download. */
  name: string
  /** Changes each time that the container starts, so the log goes on. */
  run: string
}

/** What a container writes, as it writes it. */
export function LogView({ id, name, run }: LogViewProps) {
  const { t, locale } = useI18n()
  const [rows, setRows] = useState<Row[]>([])
  const [tail, setTail] = useState<number>(500)
  const [search, setSearch] = useState('')
  const [time, setTime] = useState(false)
  const [wrap, setWrap] = useState(true)
  const [following, setFollowing] = useState(true)
  const nextKey = useRef(1)
  const last = useRef<string | undefined>(undefined)
  const box = useRef<HTMLDivElement>(null)

  const stream = useStream('containersLogs', {
    restart: `${run}/${tail}`,
    input: () => ({ path: { id }, query: last.current ? { since: last.current } : { tail } }),
    onEvent: ({ lines }) => {
      last.current = lines.at(-1)?.time ?? last.current
      const added = lines.map((line) => ({ ...line, key: nextKey.current++ }))
      setRows((current) => [...current, ...added].slice(-kept))
    },
  })

  const restart = (lines: number) => {
    last.current = undefined
    setRows([])
    setTail(lines)
  }

  const shown = useMemo(() => {
    const wanted = search.trim().toLowerCase()
    return wanted === '' ? rows : rows.filter((row) => stripAnsi(row.text).toLowerCase().includes(wanted))
  }, [rows, search])

  // Stay at the end while the person is there. Going up to read stops it.
  useEffect(() => {
    if (following && box.current) {
      box.current.scrollTop = box.current.scrollHeight
    }
  }, [shown, following, wrap, time])

  const download = () => {
    const text = shown.map((row) => `${row.time} ${row.stream} ${stripAnsi(row.text)}\n`).join('')
    const link = document.createElement('a')
    link.href = URL.createObjectURL(new Blob([text], { type: 'text/plain' }))
    link.download = `${name}.log`
    link.click()
    URL.revokeObjectURL(link.href)
  }

  const toggle = (label: string, value: boolean, change: (value: boolean) => void) => (
    <label className="flex cursor-pointer items-center gap-2 text-[13px] text-muted">
      <input type="checkbox" checked={value} onChange={(event) => change(event.target.checked)} className="size-4 cursor-pointer accent-accent" />
      {label}
    </label>
  )

  return (
    <div>
      <div className="mb-3 flex flex-wrap items-center gap-x-4 gap-y-2">
        <SearchField value={search} onChange={setSearch} label={t('containers.logs.search')} />
        <label className="flex items-center gap-2 text-[13px] text-muted">
          {t('containers.logs.tail')}
          <select
            value={tail}
            onChange={(event) => restart(Number(event.target.value))}
            className="h-9 cursor-pointer rounded-lg border border-line-strong bg-surface px-2 text-sm text-ink"
          >
            {tails.map((value) => (
              <option key={value} value={value}>
                {value}
              </option>
            ))}
          </select>
        </label>
        {toggle(t('containers.logs.time'), time, setTime)}
        {toggle(t('containers.logs.wrap'), wrap, setWrap)}
        <div className="ml-auto flex items-center gap-1">
          <LiveBadge stream={stream} />
          <IconButton label={t('containers.logs.download')} onClick={download} disabled={shown.length === 0}>
            <DownloadIcon className="size-[18px]" />
          </IconButton>
          <IconButton label={t('containers.logs.clear')} onClick={() => setRows([])} disabled={rows.length === 0}>
            <TrashIcon className="size-[18px]" />
          </IconButton>
        </div>
      </div>
      <div className="relative">
        <div
          ref={box}
          role="log"
          aria-label={t('containers.logs.label', { name })}
          // Reading aloud every line of a program that writes a lot helps nobody.
          aria-live="off"
          tabIndex={0}
          onScroll={(event) => {
            const { scrollTop, scrollHeight, clientHeight } = event.currentTarget
            setFollowing(scrollHeight - scrollTop - clientHeight < 40)
          }}
          className={cx(
            'h-[60dvh] min-h-72 overflow-auto rounded-xl border border-line bg-term py-3 font-mono text-[12.5px] leading-5 text-term-ink',
            wrap ? 'break-words whitespace-pre-wrap' : 'whitespace-pre',
          )}
        >
          {shown.map((row) => (
            <Line key={row.key} row={row} locale={locale} time={time} />
          ))}
          {shown.length === 0 && (
            <p className="px-4 text-term-faint">
              {rows.length > 0 ? t('containers.logs.noMatches') : stream.state === 'connecting' ? t('common.loading') : t('containers.logs.empty')}
            </p>
          )}
        </div>
        {!following && shown.length > 0 && (
          <button
            type="button"
            onClick={() => setFollowing(true)}
            className="absolute right-5 bottom-4 cursor-pointer rounded-full bg-accent px-3 py-1.5 text-xs font-medium text-on-accent shadow-float"
          >
            {t('containers.logs.follow')}
          </button>
        )}
      </div>
    </div>
  )
}
