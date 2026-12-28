import assert from 'node:assert/strict'
import { test } from 'node:test'
import { eventParser, type ServerEvent } from './sse.ts'

function parseAll(chunks: string[]): ServerEvent[] {
  const events: ServerEvent[] = []
  const parse = eventParser((event) => events.push(event))
  for (const chunk of chunks) {
    parse(chunk)
  }
  return events
}

test('an event is complete at its empty line', () => {
  assert.deepEqual(parseAll(['data: {"a":1}\n']), [])
  assert.deepEqual(parseAll(['data: {"a":1}\n\n']), [{ name: '', data: '{"a":1}' }])
})

test('an event can have a name', () => {
  assert.deepEqual(parseAll(['event: problem\ndata: {"code":"x"}\n\ndata: 2\n\n']), [
    { name: 'problem', data: '{"code":"x"}' },
    { name: '', data: '2' },
  ])
})

test('the text can arrive in pieces of any size', () => {
  const text = 'event: end\ndata: {}\n\ndata: {"n":1}\n\n'
  const whole = parseAll([text])
  assert.equal(whole.length, 2)
  for (let size = 1; size < text.length; size++) {
    const pieces: string[] = []
    for (let start = 0; start < text.length; start += size) {
      pieces.push(text.slice(start, start + size))
    }
    assert.deepEqual(parseAll(pieces), whole, `in pieces of ${size}`)
  }
})

test('comments and unknown fields are ignored', () => {
  assert.deepEqual(parseAll([': ping\n\n', 'id: 7\nretry: 1000\ndata: 1\n\n', ': ping\n\n']), [{ name: '', data: '1' }])
})

test('an event without data is not an event', () => {
  assert.deepEqual(parseAll(['event: end\n\n', 'data: 1\n\n']), [{ name: '', data: '1' }])
})

test('the lines of the data are joined, and the other line endings work', () => {
  assert.deepEqual(parseAll(['data: a\r\ndata: b\r\n\r\n']), [{ name: '', data: 'a\nb' }])
  assert.deepEqual(parseAll(['data:no space\n\n', 'data:  two spaces\n\n']), [
    { name: '', data: 'no space' },
    { name: '', data: ' two spaces' },
  ])
})
