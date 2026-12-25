import { describe, expect, it } from 'vitest'
import type { SchemaProperty } from './api'
import { prefillFromFilter } from './prefill'

const byKey = new Map<string, SchemaProperty>([
  ['status', { key: 'status', name: 'Status', type: 'STATUS' } as SchemaProperty],
  ['tags', { key: 'tags', name: 'Tags', type: 'MULTI_SELECT', options: [] } as SchemaProperty],
  ['due', { key: 'due', name: 'Due', type: 'DATE' } as SchemaProperty],
  ['done', { key: 'done', name: 'Done', type: 'CHECKBOX' } as SchemaProperty],
])

describe('prefillFromFilter', () => {
  it('takes EQ values from an and chain', () => {
    const out = prefillFromFilter(
      {
        and: [
          { property: 'status', op: 'EQ', value: 'Doing' },
          { property: 'done', op: 'EQ', value: false },
        ],
      },
      byKey,
    )
    expect(out).toEqual({ title: undefined, properties: { status: 'Doing', done: false } })
  })

  it('takes CONTAINS on MULTI_SELECT only', () => {
    const out = prefillFromFilter(
      {
        and: [
          { property: 'tags', op: 'CONTAINS', value: 'infra' },
          { property: 'status', op: 'EQ', value: undefined },
        ],
      },
      byKey,
    )
    expect(out.properties).toEqual({ tags: 'infra' })
  })

  it('ignores conditions under an or', () => {
    const out = prefillFromFilter(
      { and: [{ or: [{ property: 'status', op: 'EQ', value: 'Todo' }] }] },
      byKey,
    )
    expect(out.properties).toEqual({})
  })

  it('ignores relative date tokens and other operators', () => {
    const out = prefillFromFilter(
      {
        and: [
          { property: 'due', op: 'EQ', value: 'TODAY' },
          { property: 'due', op: 'EQ', value: 'TODAY-7' },
          { property: 'status', op: 'NEQ', value: 'Done' },
        ],
      },
      byKey,
    )
    expect(out.properties).toEqual({})
  })

  it('first value wins per property', () => {
    const out = prefillFromFilter(
      {
        and: [
          { property: 'status', op: 'EQ', value: 'Todo' },
          { property: 'status', op: 'EQ', value: 'Doing' },
        ],
      },
      byKey,
    )
    expect(out.properties).toEqual({ status: 'Todo' })
  })

  it('takes the title separately', () => {
    const out = prefillFromFilter({ property: 'title', op: 'EQ', value: 'Fix server' }, byKey)
    expect(out).toEqual({ title: 'Fix server', properties: {} })
  })

  it('returns nothing for no filter', () => {
    expect(prefillFromFilter(null, byKey)).toEqual({ title: undefined, properties: {} })
    expect(prefillFromFilter(undefined, byKey)).toEqual({ title: undefined, properties: {} })
  })
})
