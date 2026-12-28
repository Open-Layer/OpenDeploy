import assert from 'node:assert/strict'
import { test } from 'node:test'
import { indent, newLine, outdent, type Edit } from './edits.ts'

/** Writes a text with its selection between "<" and ">", or "|" for the cursor. */
function apply(marked: string, change: (text: string, start: number, end: number) => Edit | undefined): string {
  const cursor = marked.indexOf('|')
  const start = cursor < 0 ? marked.indexOf('<') : cursor
  const end = cursor < 0 ? marked.indexOf('>') - 1 : cursor
  const text = marked.replace(/[|<>]/g, '')
  const edit = change(text, start, end)
  if (!edit) {
    return marked
  }
  const out = text.slice(0, edit.from) + edit.text + text.slice(edit.to)
  return edit.start === edit.end ? `${out.slice(0, edit.start)}|${out.slice(edit.start)}` : `${out.slice(0, edit.start)}<${out.slice(edit.start, edit.end)}>${out.slice(edit.end)}`
}

test('indent adds spaces until the next step, or moves the lines', () => {
  assert.equal(apply('|', indent), '  |')
  assert.equal(apply('a|', indent), 'a |')
  assert.equal(apply('a: <b>', indent), 'a:  |')
  assert.equal(apply('x\n<a\n\nb>\nc', indent), 'x\n  <a\n\n  b>\nc')
  assert.equal(apply('<a\n>b', indent), '  <a\n>b')
})

test('outdent takes a step away', () => {
  assert.equal(apply('    a|', outdent), '  a|')
  assert.equal(apply(' |a', outdent), '|a')
  assert.equal(apply('a|', outdent), 'a|')
  assert.equal(apply('  <a\n    b>', outdent), '<a\n  b>')
})

test('newLine keeps the indentation', () => {
  assert.equal(apply('a|', newLine), 'a\n|')
  assert.equal(apply('services:|', newLine), 'services:\n  |')
  assert.equal(apply('  web:|', newLine), '  web:\n    |')
  assert.equal(apply('    image: nginx|', newLine), '    image: nginx\n    |')
  // Not with apply, which writes a selection with this sign.
  assert.equal(newLine('    command: >-', 15, 15).text, '\n      ')
  assert.equal(apply('      - "80:80"|', newLine), '      - "80:80"\n      |')
  assert.equal(apply('  - type: bind|', newLine), '  - type: bind\n    |')
  assert.equal(apply('  - bind:|', newLine), '  - bind:\n      |')
  assert.equal(apply('# note:|', newLine), '# note:\n|')
  assert.equal(apply('  a: b|c', newLine), '  a: b\n  |c')
})
