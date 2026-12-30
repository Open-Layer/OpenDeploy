// Reads the contract of the API, to show it in a page. It understands what
// the code of the panel writes in docs/openapi.json, and not all of OpenAPI.

export interface Schema {
  $ref?: string
  type?: string | string[]
  format?: string
  description?: string
  properties?: Record<string, Schema>
  required?: string[]
  additionalProperties?: Schema | boolean
  items?: Schema
  anyOf?: Schema[]
  enum?: string[]
  pattern?: string
  minimum?: number
  maximum?: number
  minLength?: number
  maxLength?: number
  maxItems?: number
}

interface OperationDoc {
  operationId: string
  tags: string[]
  summary: string
  description?: string
  /** It stays only for the programs that already use it. */
  deprecated?: boolean
  parameters?: { name: string; in: string; required: boolean; description?: string; schema: Schema }[]
  requestBody?: { content: Record<string, { schema: Schema }> }
  responses: Record<string, { content?: Record<string, { schema: Schema }> }>
  'x-permission': string
  'x-event'?: Schema
}

export interface Contract {
  info: { title: string; version: string; description?: string }
  servers: { url: string }[]
  tags: { name: string; description?: string }[]
  paths: Record<string, Record<string, OperationDoc>>
  components: { schemas: Record<string, Schema> }
}

/** A value of a request or of an answer, in a flat list: "env[].name". */
export interface Field {
  name: string
  type: string
  required: boolean
  description?: string
  /** The values that it accepts, when they are a few. */
  values: string[]
  /** Its limits, with the words of JSON Schema, as "maximum 10000". */
  limits: string[]
}

export interface Operation {
  id: string
  method: string
  path: string
  summary: string
  description?: string
  permission: string
  parameters: Field[]
  body: Field[]
  /** What it answers with. */
  answer: { kind: 'json' | 'empty' | 'stream' | 'socket' | 'file'; type: string; fields: Field[] }
}

export interface Group {
  name: string
  description?: string
  operations: Operation[]
}

/** How deep the fields inside of other fields are listed. */
const maxDepth = 6

function resolve(contract: Contract, schema: Schema): Schema {
  if (!schema.$ref) {
    return schema
  }
  const { $ref, ...own } = schema
  return { ...contract.components.schemas[$ref.split('/').at(-1) ?? ''], ...own }
}

/** The schema of a value that can also be null, without the null. */
function presentOf(contract: Contract, schema: Schema): { schema: Schema; nullable: boolean } {
  const resolved = resolve(contract, schema)
  if (resolved.anyOf) {
    const { anyOf, ...own } = resolved
    const present = anyOf.find((option) => option.type !== 'null')
    return { schema: { ...(present ? resolve(contract, present) : {}), ...own }, nullable: anyOf.some((option) => option.type === 'null') }
  }
  if (Array.isArray(resolved.type)) {
    const type = resolved.type.find((name) => name !== 'null')
    return { schema: { ...resolved, type }, nullable: resolved.type.includes('null') }
  }
  return { schema: resolved, nullable: false }
}

/** The type of a value in a few words, as "string[]" or "integer | null". */
export function typeOf(contract: Contract, original: Schema): string {
  const { schema, nullable } = presentOf(contract, original)
  let type = typeof schema.type === 'string' ? schema.type : 'any'
  if (type === 'array' && schema.items) {
    type = `${typeOf(contract, schema.items)}[]`
  } else if (type === 'object' && typeof schema.additionalProperties === 'object') {
    type = `map<${typeOf(contract, schema.additionalProperties)}>`
  } else if (type === 'string' && schema.format) {
    type = schema.format
  }
  return nullable ? `${type} | null` : type
}

const limitWords = ['minimum', 'maximum', 'minLength', 'maxLength', 'maxItems', 'pattern'] as const

function limitsOf(schema: Schema): string[] {
  return limitWords.filter((word) => schema[word] !== undefined).map((word) => `${word} ${schema[word]}`)
}

function fieldOf(contract: Contract, name: string, original: Schema, required: boolean, description?: string): Field {
  const { schema } = presentOf(contract, original)
  const inner = schema.type === 'array' && schema.items ? presentOf(contract, schema.items).schema : schema
  const text = description ?? original.description ?? schema.description
  return {
    name,
    type: typeOf(contract, original),
    required,
    ...(text !== undefined && { description: text }),
    values: inner.enum ?? [],
    limits: limitsOf(schema),
  }
}

/** Lists the fields of a value, also the ones inside of others. */
export function fieldsOf(contract: Contract, original: Schema, prefix = '', depth = 0): Field[] {
  const { schema } = presentOf(contract, original)
  if (depth > maxDepth) {
    return []
  }
  if (schema.type === 'array' && schema.items) {
    return fieldsOf(contract, schema.items, `${prefix}[]`, depth + 1)
  }
  if (typeof schema.additionalProperties === 'object') {
    return fieldsOf(contract, schema.additionalProperties, `${prefix}.*`, depth + 1)
  }
  return Object.entries(schema.properties ?? {}).flatMap(([name, property]) => {
    const path = prefix === '' ? name : `${prefix}.${name}`
    return [fieldOf(contract, path, property, schema.required?.includes(name) ?? false), ...fieldsOf(contract, property, path, depth + 1)]
  })
}

/** The type of the body of an operation that receives or returns a file. */
const fileType = 'application/octet-stream'

function answerOf(contract: Contract, operation: OperationDoc): Operation['answer'] {
  if (operation['x-event']) {
    const event = operation['x-event']
    return { kind: 'stream', type: typeOf(contract, event), fields: fieldsOf(contract, event) }
  }
  if (operation.responses['101']) {
    return { kind: 'socket', type: '', fields: [] }
  }
  const success = Object.entries(operation.responses).find(([status]) => status.startsWith('2'))?.[1]
  if (success?.content?.[fileType]) {
    return { kind: 'file', type: '', fields: [] }
  }
  const schema = success?.content?.['application/json']?.schema
  return schema ? { kind: 'json', type: typeOf(contract, schema), fields: fieldsOf(contract, schema) } : { kind: 'empty', type: '', fields: [] }
}

const methodOrder = ['get', 'post', 'put', 'patch', 'delete']

/** Returns the operations of the API by their group, in the order of the contract. */
export function groupsOf(contract: Contract): Group[] {
  const groups = new Map<string, Group>(contract.tags.map((tag) => [tag.name, { ...tag, operations: [] }]))
  for (const [path, methods] of Object.entries(contract.paths)) {
    for (const method of methodOrder) {
      const operation = methods[method]
      if (!operation || operation.deprecated) {
        continue
      }
      const body = operation.requestBody?.content['application/json']?.schema
      const file = operation.requestBody?.content[fileType]?.schema
      groups.get(operation.tags[0] ?? '')?.operations.push({
        id: operation.operationId,
        method: method.toUpperCase(),
        path,
        summary: operation.summary,
        ...(operation.description !== undefined && { description: operation.description }),
        permission: operation['x-permission'],
        parameters: (operation.parameters ?? []).map((parameter) =>
          fieldOf(contract, parameter.name, parameter.schema, parameter.required, parameter.description),
        ),
        body: body ? fieldsOf(contract, body) : file ? [fieldOf(contract, fileType, file, true)] : [],
        answer: answerOf(contract, operation),
      })
    }
  }
  return [...groups.values()].filter((group) => group.operations.length > 0)
}
