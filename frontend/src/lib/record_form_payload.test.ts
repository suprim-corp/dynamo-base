import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import type { CollectionRecord } from './collections'
import { recordFormSnapshot, recordToForm } from './record_form'
import { buildRecordSubmission } from './record_form_payload'

const collection: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true },
    { name: 'title', type: 'text' },
    { name: 'views', type: 'number' },
    { name: 'published', type: 'bool' },
    { name: 'tags', type: 'select', maxSelect: 2 },
    { name: 'meta', type: 'json' },
    { name: 'due', type: 'date' },
    { name: 'owner', type: 'relation', collectionId: 'col_authors' },
    { name: 'photo', type: 'file', maxSelect: 1 },
  ],
}

function valuesFor(
  overrides: Record<string, unknown> = {},
): ReturnType<typeof recordToForm> {
  return {
    ...recordToForm(collection, null),
    ...overrides,
  } as ReturnType<typeof recordToForm>
}

describe('record form payload', () => {
  it('builds a typed JSON payload for create', () => {
    const values = valuesFor({
      title: 'Hello',
      views: ' 12 ',
      published: true,
      tags: ['news', 'go'],
      meta: '{"theme":"dark","count":2}',
      due: '2026-01-02T03:04:05',
      owner: 'author1',
    })
    const { submission, errors } = buildRecordSubmission(collection, values, { creating: true })
    assert.deepEqual(errors, {})
    assert.ok(submission?.body)
    const body = submission.body
    assert.equal(body.title, 'Hello')
    assert.equal(body.views, 12)
    assert.equal(body.published, true)
    assert.deepEqual(body.tags, ['news', 'go'])
    assert.deepEqual(body.meta, { theme: 'dark', count: 2 })
    const expectedDue = new Date('2026-01-02T03:04:05')
      .toISOString()
    assert.equal(body.due, expectedDue)
    assert.equal(body.owner, 'author1')
    assert.equal(body.photo, undefined)
  })

  it('reports client validation errors for invalid numbers, dates and JSON', () => {
    const values = valuesFor({
      views: 'abc',
      due: 'not-a-date',
      meta: '{broken',
    })
    const { errors } = buildRecordSubmission(collection, values, { creating: true })
    assert.equal(errors.views, 'Must be a number.')
    assert.equal(errors.due, 'Must be a valid date.')
    assert.equal(errors.meta, 'Must be valid JSON.')
  })

  it('clears optional values with null or arrays in JSON mode', () => {
    const values = valuesFor({
      views: '',
      tags: [],
      meta: '',
      due: '',
      owner: '',
    })
    const { submission, errors } = buildRecordSubmission(collection, values, { creating: false })
    assert.deepEqual(errors, {})
    const body = submission?.body ?? {}
    assert.equal(body.views, null)
    assert.deepEqual(body.tags, [])
    assert.equal(body.meta, null)
    assert.equal(body.due, null)
    assert.equal(body.owner, null)
  })

  it('builds multipart data with typed values, file removals and uploads', () => {
    const file = new File(['hello'], 'new.txt', { type: 'text/plain' })
    const values = valuesFor({
      title: 'Updated',
      views: '',
      published: false,
      tags: [],
      meta: '"true"',
      due: '',
      owner: '',
      photo: { existing: ['old.txt'], removed: ['old.txt'], files: [file] },
    })
    const { submission, errors } = buildRecordSubmission(collection, values, { creating: false })
    assert.deepEqual(errors, {})
    const form = submission?.formData
    assert.ok(form instanceof FormData)
    assert.equal(form.get('title'), 'Updated')
    assert.equal(form.get('views'), '')
    assert.equal(form.get('published'), 'false')
    assert.deepEqual(form.getAll('tags'), [''])
    assert.equal(form.get('meta'), '"true"')
    assert.equal(form.get('due'), '')
    assert.equal(form.get('owner'), '')
    assert.deepEqual(form.getAll('photo-'), ['old.txt'])
    const uploaded = form.get('photo+')
    assert.ok(uploaded instanceof File)
    assert.equal(uploaded.name, 'new.txt')
  })

  it('sends file removals in JSON mode when no new file is uploaded', () => {
    const values = valuesFor({
      title: 'Keep title',
      photo: { existing: ['old.txt'], removed: ['old.txt'], files: [] },
    })
    const { submission } = buildRecordSubmission(collection, values, { creating: false })
    assert.ok(submission?.body)
    assert.deepEqual(submission.body['photo-'], ['old.txt'])
    assert.equal(submission.formData, undefined)
  })

  it('initializes form values and snapshots file changes', () => {
    const record = {
      id: 'rec1',
      title: 'Saved',
      views: 4,
      published: true,
      tags: ['a'],
      meta: { ok: true },
      due: '2026-01-02T03:04:05.000Z',
      owner: 'author1',
      photo: ['pic.png'],
    }
    const values = recordToForm(collection, record)
    assert.equal(values.title, 'Saved')
    assert.equal(values.views, '4')
    assert.equal(values.published, true)
    assert.deepEqual(values.tags, ['a'])
    assert.match(String(values.meta), /"ok": true/)
    assert.deepEqual(values.photo, { existing: ['pic.png'], removed: [], files: [] })
    const before = recordFormSnapshot(collection, values)
    const changed = {
      ...values,
      photo: {
        existing: ['pic.png'],
        removed: ['pic.png'],
        files: [new File(['x'], 'x.txt')],
      },
    }
    assert.notEqual(recordFormSnapshot(collection, changed), before)
  })
})
