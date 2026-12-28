import { memo, useEffect, useMemo, useRef, useState } from 'react'
import { useStream } from '../api/useStream.ts'
import { DownloadIcon } from '../components/icons.tsx'
import { IconButton } from '../components/ui/Button.tsx'
import { LiveBadge } from '../components/ui/LiveBadge.tsx'
import { useI18n } from '../i18n/I18nProvider.tsx'
import { parseAnsi, stripAnsi } from '../lib/ansi.ts'
import { download } from '../lib/download.ts'
import { useServer } from '../servers/ServersProvider.tsx'

/** How many lines are on the screen. The file of the download has all of them. */
const kept = 3000

const Line = memo(function Line({ text }: { text: string }) {
  return (
    <div className="min-h-5 px-4">
      {parseAnsi(text).map((part, index) => (
        <span key={index} className={part.className} style={{ color: part.color, backgroundColor: part.background }}>
          {part.text}
        </span>
      ))}
    </div>
  )
})

interface BuildLogProps {
  stack: string
  release: number
  running: boolean
}

/** What the builds of a deployment write, as they write it. */
export function BuildLog({ stack, release, running }: BuildLogProps) {
  const { t } = useI18n()
  const { id: server } = useServer()
  const [text, setText] = useState('')
  const [following, setFollowing] = useState(true)
  const box = useRef<HTMLDivElement>(null)
  // Each connection starts with all that they wrote until then.
  const starts = useRef(true)
  const stream = useStream('stacksLog', {
    server,
    restart: `${stack}/${release}`,
    input: () => {
      starts.current = true
      return { path: { name: stack, number: release } }
    },
    onEvent: (event) => {
      const again = starts.current
      starts.current = false
      setText((current) => (again ? event.text : current + event.text))
    },
  })
  const lines = useMemo(() => text.replace(/\n$/, '').split('\n').slice(-kept), [text])

  useEffect(() => {
    if (following && box.current) {
      box.current.scrollTop = box.current.scrollHeight
    }
  }, [lines, following])

  const label = t('git.log.title', { number: release })
  return (
    <div>
      <div className="mb-2 flex items-center gap-2">
        <h3 className="min-w-0 flex-1 truncate text-[13px] font-medium text-muted">{label}</h3>
        {running && <LiveBadge stream={stream} />}
        <IconButton label={t('git.log.download')} disabled={text === ''} onClick={() => download(`${stack}-${release}.log`, stripAnsi(text), 'text/plain')}>
          <DownloadIcon className="size-[18px]" />
        </IconButton>
      </div>
      <div
        ref={box}
        role="log"
        aria-label={label}
        // Reading aloud every line of a build helps nobody.
        aria-live="off"
        tabIndex={0}
        onScroll={(event) => {
          const { scrollTop, scrollHeight, clientHeight } = event.currentTarget
          setFollowing(scrollHeight - scrollTop - clientHeight < 40)
        }}
        className="max-h-[55dvh] min-h-24 overflow-auto rounded-lg border border-line bg-term py-3 font-mono text-[12.5px] leading-5 break-words whitespace-pre-wrap text-term-ink"
      >
        {text === '' ? (
          <p className="px-4 text-term-faint">{t(stream.state === 'connecting' ? 'common.loading' : running ? 'git.log.waiting' : 'git.log.empty')}</p>
        ) : (
          lines.map((line, index) => <Line key={index} text={line} />)
        )}
      </div>
    </div>
  )
}
