import assert from 'node:assert/strict'
import { test } from 'node:test'
import { joinCommand, splitCommand } from './command.ts'

test('splitCommand divides a command into words', () => {
  assert.deepEqual(splitCommand('nginx -g "daemon off;"'), ['nginx', '-g', 'daemon off;'])
  assert.deepEqual(splitCommand("  sh   -c 'echo \"$HOME\" *'  "), ['sh', '-c', 'echo "$HOME" *'])
  assert.deepEqual(splitCommand('a\\ b "c \\" d" \\\\'), ['a b', 'c " d', '\\'])
  assert.deepEqual(splitCommand(`it'\\''s`), undefined)
  assert.deepEqual(splitCommand(`'it'\\''s'`), ["it's"])
  assert.deepEqual(splitCommand(`one "" ''`), ['one', '', ''])
  assert.deepEqual(splitCommand('--name="two words"'), ['--name=two words'])
  assert.deepEqual(splitCommand('a\nb\tc'), ['a', 'b', 'c'])
  assert.deepEqual(splitCommand(''), [])
})

test('splitCommand says when a quote does not end', () => {
  assert.equal(splitCommand('echo "hello'), undefined)
  assert.equal(splitCommand("echo 'hello"), undefined)
})

test('joinCommand is the opposite of splitCommand', () => {
  for (const words of [
    ['nginx', '-g', 'daemon off;'],
    ['sh', '-c', `echo "it's $HOME" && exit\n`],
    ['', ' ', '\\', '"', "'", "''"],
    ['--flag=value', '/usr/bin/x', 'a:b@c%d+e,f'],
    ['ñandú', '日本'],
    [],
  ]) {
    assert.deepEqual(splitCommand(joinCommand(words)), words, joinCommand(words))
  }
  assert.equal(joinCommand(['redis-server', '--appendonly', 'yes']), 'redis-server --appendonly yes')
})
