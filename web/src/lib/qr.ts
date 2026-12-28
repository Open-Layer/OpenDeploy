/**
 * QR codes, as ISO/IEC 18004 describes them.
 *
 * It only does what the panel needs: a text as bytes, with the level M of error
 * correction, which reads well also when 15% of the code is damaged. The secret
 * of a second factor is in the code, so nothing outside the browser draws it.
 */

/** The bytes of error correction of each block, and how many blocks there are, by version. */
const correction: readonly (readonly [bytes: number, blocks: number])[] = [
  [10, 1], [16, 1], [26, 1], [18, 2], [24, 2], [16, 4], [18, 4], [22, 4], [22, 5], [26, 5],
  [30, 5], [22, 8], [22, 9], [24, 9], [24, 10], [28, 10], [28, 11], [26, 13], [26, 14], [26, 16],
]

/** A square of modules by row and column. Undefined is one that nobody drew yet. */
type Grid = (boolean | undefined)[][]

const cell = (grid: Grid, row: number, column: number) => grid[row]?.[column]

function draw(grid: Grid, row: number, column: number, dark: boolean) {
  const line = grid[row]
  if (line && column >= 0 && column < line.length) {
    line[column] = dark
  }
}

/** The bits of a number, from the most important one. */
const bitsOf = (value: number, length: number) => Array.from({ length }, (_, i) => ((value >> (length - 1 - i)) & 1) === 1)

// --- Error correction: Reed-Solomon over the field of 256 elements ---

const powers: number[] = []
const logarithms: number[] = []
for (let exponent = 0, value = 1; exponent < 255; exponent++) {
  powers[exponent] = value
  logarithms[value] = exponent
  value = value & 0x80 ? (value << 1) ^ 0x11d : value << 1
}

function multiply(a: number, b: number): number {
  return a === 0 || b === 0 ? 0 : (powers[((logarithms[a] ?? 0) + (logarithms[b] ?? 0)) % 255] ?? 0)
}

/** The polynomial whose roots are the first powers, without its first coefficient, which is 1. */
function generator(degree: number): number[] {
  let polynomial = [1]
  for (let root = 0; root < degree; root++) {
    const next = [...polynomial, 0]
    polynomial.forEach((coefficient, i) => {
      next[i + 1] = (next[i + 1] ?? 0) ^ multiply(coefficient, powers[root] ?? 0)
    })
    polynomial = next
  }
  return polynomial.slice(1)
}

function remainder(data: readonly number[], divisor: readonly number[]): number[] {
  const rest = divisor.map(() => 0)
  for (const byte of data) {
    const factor = byte ^ (rest.shift() ?? 0)
    rest.push(0)
    divisor.forEach((coefficient, i) => {
      rest[i] = (rest[i] ?? 0) ^ multiply(coefficient, factor)
    })
  }
  return rest
}

// --- What does not depend on the text ---

/** Where the centers of the small squares are, in both directions. */
function alignments(version: number): number[] {
  if (version === 1) {
    return []
  }
  const count = Math.floor(version / 7) + 2
  const last = version * 4 + 10
  const step = Math.ceil((last - 6) / (count - 1) / 2) * 2
  return [6, ...Array.from({ length: count - 1 }, (_, i) => last - step * (count - 2 - i))]
}

/** Draws the parts that help to find the code, and keeps the place of the format. */
function frame(version: number): Grid {
  const size = version * 4 + 17
  const grid: Grid = Array.from({ length: size }, () => Array.from({ length: size }, () => undefined))
  for (let i = 0; i < size; i++) {
    draw(grid, 6, i, i % 2 === 0)
    draw(grid, i, 6, i % 2 === 0)
  }
  for (const [top, left] of [[0, 0], [0, size - 7], [size - 7, 0]] as const) {
    for (let row = -1; row <= 7; row++) {
      for (let column = -1; column <= 7; column++) {
        const ring = Math.max(Math.abs(row - 3), Math.abs(column - 3))
        draw(grid, top + row, left + column, ring !== 2 && ring !== 4)
      }
    }
  }
  const centers = alignments(version)
  const end = centers.length - 1
  centers.forEach((row, i) => {
    centers.forEach((column, j) => {
      // The three corners have the big squares.
      if ((i === 0 && (j === 0 || j === end)) || (i === end && j === 0)) {
        return
      }
      for (let y = -2; y <= 2; y++) {
        for (let x = -2; x <= 2; x++) {
          draw(grid, row + y, column + x, Math.max(Math.abs(x), Math.abs(y)) !== 1)
        }
      }
    })
  })
  writeFormat(grid, 0)
  if (version >= 7) {
    let rest = version
    for (let i = 0; i < 12; i++) {
      rest = (rest << 1) ^ ((rest >> 11) * 0x1f25)
    }
    bitsOf((version << 12) | rest, 18)
      .reverse()
      .forEach((bit, i) => {
        const [far, near] = [size - 11 + (i % 3), Math.floor(i / 3)]
        draw(grid, near, far, bit)
        draw(grid, far, near, bit)
      })
  }
  return grid
}

/** Writes the level of correction and the mask, twice. */
function writeFormat(grid: Grid, mask: number) {
  // The level M is 00.
  let rest = mask
  for (let i = 0; i < 10; i++) {
    rest = (rest << 1) ^ ((rest >> 9) * 0x537)
  }
  const bits = bitsOf(((mask << 10) | rest) ^ 0x5412, 15).reverse()
  const size = grid.length
  bits.forEach((bit, i) => {
    // Next to the first square, around its corner and without the dotted lines.
    if (i < 8) {
      draw(grid, i < 6 ? i : i + 1, 8, bit)
      draw(grid, 8, size - 1 - i, bit)
    } else {
      draw(grid, 8, i === 8 ? 7 : 14 - i, bit)
      draw(grid, size - 15 + i, 8, bit)
    }
  })
  draw(grid, size - 8, 8, true)
}

const masks: readonly ((row: number, column: number) => boolean)[] = [
  (row, column) => (row + column) % 2 === 0,
  (row) => row % 2 === 0,
  (_, column) => column % 3 === 0,
  (row, column) => (row + column) % 3 === 0,
  (row, column) => (Math.floor(row / 2) + Math.floor(column / 3)) % 2 === 0,
  (row, column) => ((row * column) % 2) + ((row * column) % 3) === 0,
  (row, column) => (((row * column) % 2) + ((row * column) % 3)) % 2 === 0,
  (row, column) => (((row + column) % 2) + ((row * column) % 3)) % 2 === 0,
]

/** The modules that are free for the text, in the order of its bits: in columns of two, up and down. */
function free(grid: Grid): (readonly [row: number, column: number])[] {
  const size = grid.length
  const out: (readonly [number, number])[] = []
  let up = true
  for (let right = size - 1; right > 0; right -= 2) {
    if (right === 6) {
      right = 5
    }
    for (let i = 0; i < size; i++) {
      const row = up ? size - 1 - i : i
      for (const column of [right, right - 1]) {
        if (cell(grid, row, column) === undefined) {
          out.push([row, column])
        }
      }
    }
    up = !up
  }
  return out
}

/** How hard a code is to read: long lines, blocks, shapes like the big squares, and too much of a color. */
function penalty(grid: Grid): number {
  const size = grid.length
  const rows = grid.map((line) => line.map((dark) => (dark ? '1' : '0')).join(''))
  const columns = Array.from({ length: size }, (_, column) => rows.map((row) => row[column]).join(''))
  let total = 0
  for (const line of [...rows, ...columns]) {
    for (const [run] of line.matchAll(/0{5,}|1{5,}/g)) {
      total += run.length - 2
    }
    // They can share a part, so each start counts.
    total += 40 * [...line.matchAll(/(?=10111010000|00001011101)/g)].length
  }
  for (let row = 1; row < size; row++) {
    for (let column = 1; column < size; column++) {
      const color = rows[row]?.[column]
      if (color === rows[row - 1]?.[column] && color === rows[row]?.[column - 1] && color === rows[row - 1]?.[column - 1]) {
        total += 3
      }
    }
  }
  const dark = rows.join('').replaceAll('0', '').length
  return total + 10 * Math.floor(Math.abs((dark * 100) / size ** 2 - 50) / 5)
}

/**
 * Draws a text as a QR code: its rows, where true is dark. The code needs a
 * white margin of four modules around it. It fails when the text is too long.
 */
export function qrOf(text: string): boolean[][] {
  const bytes = [...new TextEncoder().encode(text)]
  for (const [index, [extra, blocks]] of correction.entries()) {
    const version = index + 1
    const grid = frame(version)
    const places = free(grid)
    const total = Math.floor(places.length / 8)
    const capacity = total - extra * blocks
    const bits = [...bitsOf(0b0100, 4), ...bitsOf(bytes.length, version < 10 ? 8 : 16), ...bytes.flatMap((byte) => bitsOf(byte, 8))]
    if (bits.length > capacity * 8) {
      continue
    }

    // The text ends with zeros, and two bytes fill what is left.
    const data = Array.from({ length: Math.ceil(Math.min(bits.length + 4, capacity * 8) / 8) }, (_, i) =>
      bitsOf(0, 8).reduce((byte, _bit, j) => (byte << 1) | (bits[i * 8 + j] ? 1 : 0), 0),
    )
    for (let filler = 0xec; data.length < capacity; filler ^= 0xec ^ 0x11) {
      data.push(filler)
    }

    // The last blocks have one byte more when they are not equal. Then the
    // bytes of all of them go in turns, so a stain damages a little of each.
    const short = Math.floor(capacity / blocks)
    const shorter = blocks - (capacity % blocks)
    const divisor = generator(extra)
    let start = 0
    const parts = Array.from({ length: blocks }, (_, i) => {
      const part = data.slice(start, start + short + (i < shorter ? 0 : 1))
      start += part.length
      return { part, check: remainder(part, divisor) }
    })
    const turns = (length: number, of: (block: (typeof parts)[number]) => number[]) =>
      Array.from({ length }, (_, i) => parts.map((block) => of(block)[i]).filter((byte) => byte !== undefined)).flat()
    const stream = [...turns(short + 1, ({ part }) => part), ...turns(extra, ({ check }) => check)].flatMap((byte) => bitsOf(byte, 8))

    const drawn = masks.map((mask, number) => {
      const copy = grid.map((line) => [...line])
      places.forEach(([row, column], i) => draw(copy, row, column, (stream[i] ?? false) !== mask(row, column)))
      writeFormat(copy, number)
      return { copy, points: penalty(copy) }
    })
    const best = drawn.reduce((least, one) => (one.points < least.points ? one : least))
    return best.copy.map((line) => line.map((dark) => dark === true))
  }
  throw new Error('the text is too long for a QR code')
}
