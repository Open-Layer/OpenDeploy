import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { AuditEntry } from '../api/schema.ts'
import { cellOf, csvOf } from './csv.ts'

const entry: AuditEntry = {
  id: 7, at: '2026-12-28T10:00:00Z', lastAt: '2026-12-28T10:00:00Z', times: 1, action: 'containers.stop', outcome: 'done', code: '',
  username: 'ana', known: true, token: '', remote: '192.0.2.7', server: 1, serverName: '', facts: [{ name: 'container', value: 'shop' }, { name: 'image', value: 'nginx:1' }],
}

test('a CSV file has a row for each entry', () => {
  assert.equal(
    csvOf([entry], () => 'Main'),
    'at,last_at,times,user,known,token,address,server,action,outcome,code,details\r\n' +
      '2026-12-28T10:00:00Z,2026-12-28T10:00:00Z,1,ana,true,,192.0.2.7,Main,containers.stop,done,,container: shop; image: nginx:1\r\n',
  )
})

test('a value with quotes, commas or lines stays in its cell', () => {
  assert.equal(cellOf('a,b'), '"a,b"')
  assert.equal(cellOf('say "hi"'), '"say ""hi"""')
  assert.equal(cellOf('one\ntwo'), '"one\ntwo"')
  assert.equal(cellOf('plain text'), 'plain text')
  assert.equal(cellOf(3), '3')
})

test('a spreadsheet does not run what somebody wrote', () => {
  for (const formula of ['=1+1', '+1', '-1', '@SUM(A1)', '\t=1', '\r=1', '\n=1']) {
    assert.ok(/^"?'/.test(cellOf(formula)), `${JSON.stringify(formula)} is not a text`)
  }
  assert.equal(cellOf('=HYPERLINK("https://example.com")'), '"\'=HYPERLINK(""https://example.com"")"')
})
