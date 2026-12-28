import { useMemo } from 'react'
import { qrOf } from '../lib/qr.ts'

/** The white margin that a QR code needs, in modules. */
const margin = 4

/** A QR code. It is dark on white also in the dark theme, because many cameras do not read the opposite. */
export function QrCode({ text, label }: { text: string; label: string }) {
  const code = useMemo(() => qrOf(text), [text])
  const size = code.length + margin * 2
  const path = code
    .flatMap((line, row) => line.map((dark, column) => (dark ? `M${column + margin} ${row + margin}h1v1h-1z` : '')))
    .join('')
  return (
    <svg role="img" aria-label={label} viewBox={`0 0 ${size} ${size}`} shapeRendering="crispEdges" className="w-full max-w-52 rounded-lg border border-line">
      <path d={`M0 0h${size}v${size}H0z`} fill="#fff" />
      <path d={path} fill="#000" />
    </svg>
  )
}
