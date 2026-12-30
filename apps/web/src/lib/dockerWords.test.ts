import assert from 'node:assert/strict'
import { test } from 'node:test'
import { loadTexts, translate } from '../i18n/messages.ts'
import { withExitCode } from './dockerWords.ts'

await loadTexts('es')

const es = (...args: Parameters<typeof translate> extends [unknown, ...infer Rest] ? Rest : never) => translate('es', ...args)

test('the exit code is in the language of the person', () => {
  assert.equal(withExitCode('exit code 1', es), 'código de salida 1')
  assert.equal(withExitCode('exit code 137\nout of memory', es), 'código de salida 137\nout of memory')
})

test('what the container wrote stays as it came', () => {
  assert.equal(withExitCode('the port is taken', es), 'the port is taken')
  assert.equal(withExitCode('exit code 3\nexit code 4', es), 'código de salida 3\nexit code 4')
  assert.equal(withExitCode('exit code 3 of a script', es), 'exit code 3 of a script')
  // Only its colors go away.
  assert.equal(withExitCode('exit code 82\n\u001b[31;1mERROR: \u001b[0mfailed to launch', es), 'código de salida 82\nERROR: failed to launch')
})
