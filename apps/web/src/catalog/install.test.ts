import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerSummary, TemplateQuestion } from '../api/schema.ts'
import { answerProblems, firstAnswers, newPassword, portsInUse, stackNameFrom, textIn, variablesOf } from './install.ts'

function question(name: string, part: Partial<TemplateQuestion> = {}): TemplateQuestion {
  const none = { en: '', es: '' }
  return { name, label: none, help: none, type: 'text', default: '', required: false, generate: 0, choices: [], opens: '', ...part }
}

test('the name of a stack comes from the one of the template', () => {
  assert.equal(stackNameFrom('wordpress', new Set()), 'wordpress')
  assert.equal(stackNameFrom('wordpress', new Set(['wordpress', 'wordpress-2'])), 'wordpress-3')
  assert.equal(stackNameFrom(' Página de Ñandú (v2)! ', new Set()), 'pagina-de-nandu-v2')
  assert.equal(stackNameFrom('日本', new Set()), 'app')
  const long = stackNameFrom('a'.repeat(200), new Set(['a'.repeat(58)]))
  assert.match(long, /^[a-z0-9][a-z0-9_-]{0,62}$/)
})

test('a password has only letters and digits, and every one is as likely', () => {
  const made = newPassword(32)
  assert.match(made, /^[A-Za-z0-9]{32}$/)
  assert.notEqual(made, newPassword(32))
  // The bytes that would make some letters more likely are not used.
  let calls = 0
  const password = newPassword(4, (bytes) => bytes.fill(calls++ === 0 ? 255 : 61))
  assert.equal(password, '9999')
  assert.equal(calls, 2)
})

test('the first answers need nothing from the person', () => {
  const questions = [
    question('PORT', { type: 'port', default: '8080' }),
    question('SSH_PORT', { type: 'port', default: '8081' }),
    question('LAST', { type: 'port', default: '65535' }),
    question('ADDRESS', { type: 'address', default: '0.0.0.0' }),
    question('PASSWORD', { type: 'password', generate: 20, required: true }),
    question('KEY', { type: 'password', required: true }),
    question('DEBUG', { type: 'boolean' }),
    question('SIZE', { type: 'choice', choices: ['s', 'm'], required: true }),
    question('COLOR', { type: 'choice', choices: ['red'] }),
  ]
  const answers = firstAnswers(questions, new Set([8080, 8081, 65535]), (length) => 'x'.repeat(length))
  assert.deepEqual(answers, {
    PORT: '8082',
    SSH_PORT: '8083',
    LAST: '65535',
    ADDRESS: '0.0.0.0',
    PASSWORD: 'x'.repeat(20),
    KEY: '',
    DEBUG: 'false',
    SIZE: 's',
    COLOR: '',
  })
  assert.deepEqual(answerProblems(questions, answers), { KEY: 'required' })
})

test('the answers are checked by their type', () => {
  const questions = [
    question('PORT', { type: 'port' }),
    question('OTHER', { type: 'port' }),
    question('SIZE', { type: 'number' }),
    question('ADDRESS', { type: 'address' }),
    question('NAME', { required: true }),
  ]
  assert.deepEqual(answerProblems(questions, { PORT: '70000', OTHER: '80a', SIZE: '1.5', ADDRESS: 'example.com', NAME: ' ' }), {
    PORT: 'port',
    OTHER: 'port',
    SIZE: 'number',
    ADDRESS: 'address',
    NAME: 'required',
  })
  assert.deepEqual(answerProblems(questions, { PORT: '80', OTHER: ' 80 ', SIZE: '-3', ADDRESS: '::1', NAME: 'a' }), { OTHER: 'repeated' })
  // Without an address, a port could be open to everybody and nobody would know.
  assert.deepEqual(answerProblems(questions, { NAME: 'a' }), { ADDRESS: 'required' })
  assert.deepEqual(answerProblems(questions, { NAME: 'a', ADDRESS: '0.0.0.0' }), {})
})

test('the ports in use come from the containers', () => {
  const container = (name: string, hostPort: number) => ({ name, ports: [{ containerPort: 80, hostIp: '', hostPort, protocol: 'tcp' }] }) as unknown as ContainerSummary
  assert.deepEqual([...portsInUse([container('web', 8080), container('inside', 0)])], [[8080, 'web']])
})

// The test of the server that has the same name reads these lines.
test('the variables have the values that the person wrote', () => {
  for (const [value, line] of [
    ['plain-1.2/x:y', 'plain-1.2/x:y'],
    ['two words', 'two words'],
    ["it's", "it's"],
    ['a\\b', 'a\\b'],
    ['a#b', 'a#b'],
    ['a$b$$c${D}', "'a$b$$c${D}'"],
    [' a #b ', "' a #b '"],
    ['"quoted"', `'"quoted"'`],
    [`'a' "b" $c \\`, `"'a' \\"b\\" $$c \\\\"`],
    ['a\\$b', '"a\\\\$$b"'],
    ["one\n'two'", `"one\\n'two'"`],
    ['\u0085a\u0085', "'\u0085a\u0085'"],
  ] as const) {
    assert.equal(variablesOf([question('X')], { X: value }), `X=${line}\n`)
  }
  const questions = [question('A'), question('PORT', { type: 'port' }), question('ADDRESS', { type: 'address' })]
  assert.equal(variablesOf(questions, { A: '', PORT: ' 80 ', ADDRESS: '::1' }), 'PORT=80\nADDRESS=[::1]\n')
})

test('a text is in the language of the person', () => {
  assert.equal(textIn('es', { en: 'Port', es: 'Puerto' }), 'Puerto')
  assert.equal(textIn('es', { en: 'Port', es: '' }), 'Port')
})
