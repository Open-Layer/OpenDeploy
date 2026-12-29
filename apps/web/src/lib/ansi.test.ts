import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseAnsi, stripAnsi } from './ansi.ts'

const esc = '\u001b'

test('a line without codes is one part', () => {
  assert.deepEqual(parseAnsi('hello [world] 50%'), [{ text: 'hello [world] 50%', className: '' }])
  assert.deepEqual(parseAnsi(''), [])
})

test('parseAnsi reads the basic styles and colors', () => {
  assert.deepEqual(parseAnsi(`${esc}[32mINFO${esc}[0m ready`), [
    { text: 'INFO', className: 'ansi-fg-2' },
    { text: ' ready', className: '' },
  ])
  assert.deepEqual(parseAnsi(`${esc}[1;4;91;44mX${esc}[22;24;39;49mY`), [
    { text: 'X', className: 'font-semibold underline ansi-fg-9 ansi-bg-4' },
    { text: 'Y', className: '' },
  ])
  assert.deepEqual(parseAnsi(`${esc}[31ma${esc}[mb`), [
    { text: 'a', className: 'ansi-fg-1' },
    { text: 'b', className: '' },
  ])
})

test('parseAnsi reads the other colors', () => {
  assert.deepEqual(parseAnsi(`${esc}[38;5;208mA${esc}[48;2;1;2;300mB`), [
    { text: 'A', className: '', color: 'rgb(255 135 0)' },
    { text: 'B', className: '', color: 'rgb(255 135 0)', background: 'rgb(1 2 255)' },
  ])
  assert.deepEqual(parseAnsi(`${esc}[38;5;3mA${esc}[38;5;244mB`), [
    { text: 'A', className: 'ansi-fg-3' },
    { text: 'B', className: '', color: 'rgb(128 128 128)' },
  ])
})

test('the codes that are not about the style disappear', () => {
  const line = `${esc}[2K${esc}[1Gdone${esc}]0;title\u0007!${esc}(B\u0007 \tend`
  assert.equal(stripAnsi(line), 'done! \tend')
  assert.deepEqual(parseAnsi(line).map((part) => part.text).join(''), 'done! \tend')
})
