import assert from 'node:assert/strict'
import { test } from 'node:test'
import type { ContainerConfig } from '../api/schema.ts'
import { asksForHostAccess, configOf, draftOf, newKey, sectionOf } from './draft.ts'

const full: ContainerConfig = {
  name: 'web',
  image: 'nginx:alpine',
  command: ['nginx', '-g', 'daemon off;'],
  entrypoint: ['/entry point.sh'],
  workingDir: '/srv',
  user: '1000:1000',
  hostname: 'web-1',
  env: [
    { name: 'TOKEN', value: ' with spaces ' },
    { name: 'EMPTY', value: '' },
  ],
  labels: { team: 'core', 'com.docker.compose.project': 'shop' },
  ports: [
    { hostIp: '127.0.0.1', hostPort: 8080, containerPort: 80, protocol: 'tcp' },
    { hostIp: '', hostPort: 0, containerPort: 53, protocol: 'udp' },
  ],
  mounts: [
    { type: 'volume', source: 'data', target: '/data', readOnly: true },
    { type: 'tmpfs', source: '', target: '/tmp', readOnly: false },
  ],
  networks: ['front', 'back'],
  restartPolicy: 'on-failure',
  maxRetries: 5,
  memoryBytes: 100_000_001,
  cpus: 0.333333333,
  tty: true,
  interactive: true,
  init: true,
  readOnlyRootfs: true,
  privileged: false,
  capAdd: [],
  capDrop: ['NET_RAW', 'CHOWN'],
  devices: [{ hostPath: '/dev/fuse', containerPath: '/dev/fuse', permissions: 'rw' }],
  hostPid: false,
  hostIpc: true,
}

test('a form that nobody changed gives back the same configuration', () => {
  const draft = draftOf(full)
  assert.equal(draft.memory, '95.37')
  assert.equal(draft.cpus, '0.333')
  assert.deepEqual(draft.toolLabels, { 'com.docker.compose.project': 'shop' })
  assert.deepEqual(draft.labels.map((row) => row.name), ['team'])
  assert.deepEqual(configOf(draft, full), { config: full, problems: [] })
})

test('a new number replaces the old one', () => {
  const draft = { ...draftOf(full), memory: '1,5', cpus: '2' }
  const { config, problems } = configOf(draft, full)
  assert.deepEqual(problems, [])
  assert.equal(config.memoryBytes, 1.5 * 1024 * 1024)
  assert.equal(config.cpus, 2)
  assert.equal(configOf({ ...draft, memory: '' }, full).config.memoryBytes, 0)
})

test('an empty form', () => {
  const draft = draftOf()
  assert.equal(draft.restartPolicy, 'unless-stopped')
  assert.deepEqual(draft.networks.map((row) => row.name), ['bridge'])
  const { config, problems } = configOf(draft)
  assert.deepEqual(problems, [])
  assert.deepEqual([config.command, config.env, config.ports, config.mounts, config.memoryBytes], [[], [], [], [], 0])
})

test('the empty lines do not count', () => {
  const draft = draftOf()
  draft.env = [{ key: newKey(), name: '', value: '' }, { key: newKey(), name: ' A ', value: '1' }]
  draft.ports = [{ key: newKey(), hostIp: '', hostPort: '', containerPort: '', protocol: 'tcp' }]
  draft.mounts = [{ key: newKey(), type: 'volume', source: '', target: '', readOnly: true }]
  const { config, problems } = configOf(draft)
  assert.deepEqual(problems, [])
  assert.deepEqual(config.env, [{ name: 'A', value: '1' }])
  assert.deepEqual([config.ports, config.mounts], [[], []])
})

test('configOf says what is wrong before asking the API', () => {
  const draft = draftOf()
  draft.command = 'echo "hello'
  draft.memory = 'a lot'
  draft.ports = [
    { key: newKey(), hostIp: '', hostPort: '80', containerPort: '', protocol: 'tcp' },
    { key: newKey(), hostIp: '', hostPort: '70000', containerPort: '80.5', protocol: 'tcp' },
  ]
  draft.labels = [
    { key: newKey(), name: 'a', value: '1' },
    { key: newKey(), name: 'a', value: '2' },
    { key: newKey(), name: '', value: '3' },
  ]
  assert.deepEqual(
    configOf(draft)
      .problems.map((problem) => `${problem.field} ${problem.code}`)
      .sort(),
    [
      'command open_quote',
      'labels[1].name duplicate',
      'labels[2].name required',
      'memoryBytes invalid_number',
      'ports[0].containerPort required',
      'ports[1].containerPort invalid_port',
      'ports[1].hostPort invalid_port',
    ],
  )
})

test('sectionOf finds the part of the form of each field', () => {
  assert.equal(sectionOf('name'), 'general')
  assert.equal(sectionOf('ports[0].hostPort'), 'ports')
  assert.equal(sectionOf('memoryBytes'), 'limits')
  assert.equal(sectionOf('capAdd'), 'advanced')
  assert.equal(sectionOf('something new'), 'advanced')
})

test('asksForHostAccess finds the options that give access to the server', () => {
  assert.equal(asksForHostAccess(draftOf()), false)
  assert.equal(asksForHostAccess({ ...draftOf(), privileged: true }), true)
  assert.equal(asksForHostAccess({ ...draftOf(), capAdd: ' ' }), false)
  assert.equal(asksForHostAccess({ ...draftOf(), networks: [{ key: 1, name: 'host' }] }), true)
  assert.equal(asksForHostAccess({ ...draftOf(), mounts: [{ key: 1, type: 'bind', source: '/', target: '/x', readOnly: true }] }), true)
  assert.equal(asksForHostAccess(draftOf(full)), true)
})
