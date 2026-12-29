import assert from 'node:assert/strict'
import { test } from 'node:test'
import { qrOf } from './qr.ts'

/**
 * Reads a code in another way than the one that draws it: it finds out what is
 * free by itself, checks the correction of each block, and returns the text.
 */
function read(code: boolean[][]): string {
  const size = code.length
  const version = (size - 17) / 4
  const at = (row: number, column: number) => (code[row]?.[column] ? 1 : 0)

  let format = 0
  for (const [row, column] of [[8, 0], [8, 1], [8, 2], [8, 3], [8, 4], [8, 5], [8, 7], [8, 8], [7, 8], [5, 8], [4, 8], [3, 8], [2, 8], [1, 8], [0, 8]] as const) {
    format = (format << 1) | at(row, column)
  }
  let again = 0
  for (let i = 0; i < 15; i++) {
    again = (again << 1) | (i < 7 ? at(size - 1 - i, 8) : at(8, size - 15 + i))
  }
  assert.equal(format, again, 'the two copies of the format are not equal')
  format ^= 0x5412
  assert.equal(format >> 13, 0, 'the level of correction is not M')
  const mask = (format >> 10) & 7
  assert.equal(at(size - 8, 8), 1, 'the module that is always dark is not')

  // The centers of the small squares, from the table of the standard.
  const centers = [
    [], [], [6, 18], [6, 22], [6, 26], [6, 30], [6, 34], [6, 22, 38], [6, 24, 42], [6, 26, 46], [6, 28, 50], [6, 30, 54], [6, 32, 58], [6, 34, 62],
    [6, 26, 46, 66], [6, 26, 48, 70], [6, 26, 50, 74], [6, 30, 54, 78], [6, 30, 56, 82], [6, 30, 58, 86], [6, 34, 62, 90],
  ][version]
  assert.ok(centers, `there is no version ${version}`)
  const reserved = (row: number, column: number) => {
    if (row === 6 || column === 6) return true
    if (row < 9 && (column < 9 || column >= size - 8)) return true
    if (row >= size - 8 && column < 9) return true
    if (version >= 7 && ((row < 6 && column >= size - 11) || (column < 6 && row >= size - 11))) return true
    return centers.some((y) =>
      centers.some((x) => {
        const corner = (y === 6 && x === 6) || (y === 6 && x === size - 7) || (y === size - 7 && x === 6)
        return !corner && Math.abs(row - y) <= 2 && Math.abs(column - x) <= 2
      }),
    )
  }
  const flips = [
    (i: number, j: number) => (i + j) % 2,
    (i: number) => i % 2,
    (_: number, j: number) => j % 3,
    (i: number, j: number) => (i + j) % 3,
    (i: number, j: number) => (Math.floor(i / 2) + Math.floor(j / 3)) % 2,
    (i: number, j: number) => ((i * j) % 2) + ((i * j) % 3),
    (i: number, j: number) => (((i * j) % 2) + ((i * j) % 3)) % 2,
    (i: number, j: number) => (((i + j) % 2) + ((i * j) % 3)) % 2,
  ][mask]
  const bits: number[] = []
  let direction = -1
  for (let right = size - 1; right > 0; right -= 2) {
    if (right === 6) right--
    for (let step = 0; step < size; step++) {
      const row = direction < 0 ? size - 1 - step : step
      for (const column of [right, right - 1]) {
        if (!reserved(row, column)) bits.push(at(row, column) ^ (flips?.(row, column) === 0 ? 1 : 0))
      }
    }
    direction = -direction
  }
  const bytes: number[] = []
  for (let i = 0; i + 8 <= bits.length; i += 8) {
    bytes.push(Number.parseInt(bits.slice(i, i + 8).join(''), 2))
  }

  // The blocks of the level M: the bytes of correction, and how many blocks have how many bytes of the text.
  const table: Record<number, [number, number, number, number]> = {
    1: [10, 1, 16, 0], 2: [16, 1, 28, 0], 3: [26, 1, 44, 0], 4: [18, 2, 32, 0], 5: [24, 2, 43, 0], 6: [16, 4, 27, 0], 7: [18, 4, 31, 0], 8: [22, 2, 38, 2],
    9: [22, 3, 36, 2], 10: [26, 4, 43, 1], 11: [30, 1, 50, 4], 12: [22, 6, 36, 2], 13: [22, 8, 37, 1], 14: [24, 4, 40, 5], 15: [24, 5, 41, 5],
    16: [28, 7, 45, 3], 17: [28, 10, 46, 1], 18: [26, 9, 43, 4], 19: [26, 3, 44, 11], 20: [26, 3, 41, 13],
  }
  const [extra, first, length, second] = table[version] ?? [0, 0, 0, 0]
  const blocks = Array.from({ length: first + second }, (_, i) => ({ length: length + (i < first ? 0 : 1), bytes: [] as number[] }))
  assert.equal(bytes.length, blocks.reduce((sum, block) => sum + block.length + extra, 0), `the version ${version} has another number of bytes`)
  let next = 0
  for (let i = 0; i <= length; i++) {
    for (const block of blocks) if (i < block.length) block.bytes.push(bytes[next++] ?? 0)
  }
  for (let i = 0; i < extra; i++) {
    for (const block of blocks) block.bytes.push(bytes[next++] ?? 0)
  }

  // A block without errors is zero in every root of its polynomial.
  const times = (a: number, b: number) => {
    let product = 0
    for (let bit = 7; bit >= 0; bit--) {
      product = (product << 1) ^ (product & 0x80 ? 0x11d : 0)
      if ((b >> bit) & 1) product ^= a
    }
    return product
  }
  let root = 1
  for (let i = 0; i < extra; i++) {
    for (const block of blocks) {
      assert.equal(block.bytes.reduce((sum, byte) => times(sum, root) ^ byte, 0), 0, `a block of the version ${version} has errors`)
    }
    root = times(root, 2)
  }

  const data = blocks.flatMap((block) => block.bytes.slice(0, block.length)).map((byte) => byte.toString(2).padStart(8, '0')).join('')
  assert.equal(data.slice(0, 4), '0100', 'it is not a text as bytes')
  const wide = version < 10 ? 8 : 16
  const count = Number.parseInt(data.slice(4, 4 + wide), 2)
  const content = Uint8Array.from({ length: count }, (_, i) => Number.parseInt(data.slice(4 + wide + i * 8, 12 + wide + i * 8), 2))
  return new TextDecoder().decode(content)
}

test('a QR code has its text, in every size', () => {
  const versions = new Set<number>()
  for (let length = 0; length <= 666; length += length < 60 ? 1 : 7) {
    const text = Array.from({ length }, (_, i) => String.fromCharCode(33 + ((i * 31 + length) % 94))).join('')
    const code = qrOf(text)
    versions.add((code.length - 17) / 4)
    assert.ok(code.every((line) => line.length === code.length))
    assert.equal(read(code), text)
  }
  assert.equal(versions.size, 20)
})

test('a QR code has the letters of every language', () => {
  assert.equal(read(qrOf('otpauth://totp/Ñandú · 日本 🚀')), 'otpauth://totp/Ñandú · 日本 🚀')
})

test('a text that does not fit is an error', () => {
  assert.equal(read(qrOf('x'.repeat(666))).length, 666)
  assert.throws(() => qrOf('x'.repeat(667)))
})
