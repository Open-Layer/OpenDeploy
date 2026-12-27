import assert from 'node:assert/strict'
import { test } from 'node:test'
import { parseEnvText } from './envText.ts'

test('parseEnvText reads the lines of a .env file', () => {
  const text = [
    '# the database',
    '',
    'HOST=db',
    'URL=postgres://user:pass@db/app?ssl=true',
    'export TOKEN="with spaces"',
    "SINGLE='a \\n b'",
    'LINES="one\\ntwo"',
    'EMPTY=',
    '  PADDED =  x  ',
    'not a variable',
    '=nothing',
  ].join('\r\n')
  assert.deepEqual(parseEnvText(text), [
    { name: 'HOST', value: 'db' },
    { name: 'URL', value: 'postgres://user:pass@db/app?ssl=true' },
    { name: 'TOKEN', value: 'with spaces' },
    { name: 'SINGLE', value: 'a \\n b' },
    { name: 'LINES', value: 'one\ntwo' },
    { name: 'EMPTY', value: '' },
    { name: 'PADDED', value: 'x' },
  ])
  assert.deepEqual(parseEnvText('just a name'), [])
})
