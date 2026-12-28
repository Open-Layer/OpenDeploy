import assert from 'node:assert/strict'
import { test } from 'node:test'
import { envTokens } from './env.ts'

test('envTokens tells the parts apart', () => {
  const text = `# Values\nexport TAG=1.2 # last\nURL=http://\${HOST}/#a\nKEY="one\ntwo $TAG" # end\nRAW='$NOT'\nnothing\nEMPTY=`
  const lines = envTokens(text)
  assert.equal(lines.map((line) => line.map((token) => token.text).join('')).join('\n'), text)
  const kinds = lines.map((line) => line.map((token) => `${token.kind} ${token.text}`))
  assert.deepEqual(kinds, [
    ['comment # Values'],
    ['plain export ', 'key TAG', 'mark =', 'plain 1.2', 'comment  # last'],
    ['key URL', 'mark =', 'plain http://', 'variable ${HOST}', 'plain /#a'],
    ['key KEY', 'mark =', 'string "one'],
    ['string two ', 'variable $TAG', 'string "', 'comment  # end'],
    ['key RAW', 'mark =', "string '$NOT'"],
    ['plain nothing'],
    ['key EMPTY', 'mark ='],
  ])
})
