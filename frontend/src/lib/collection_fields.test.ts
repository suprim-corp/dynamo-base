import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import {
  canIndexField,
  createField,
  duplicateField,
  editableField,
  fieldTypeLabel,
  listText,
  parseListText,
  replaceFieldType,
} from './collection_field_types'
import { toFieldPayload, validateFields } from './collection_fields'

describe('collection field helpers', () => {
  it('creates defaults for structured field types', () => {
    const select = createField('select', 'status')
    assert.deepEqual(select.values, [])
    assert.equal(select.maxSelect, 1)
    assert.equal(select.minSelect, 0)

    const file = createField('file', 'cover')
    assert.equal(file.maxSelect, 1)
    assert.equal(file.maxSize, 0)
    assert.deepEqual(file.mimeTypes, [])
    assert.equal(file.protected, false)

    const relation = createField('relation', 'author')
    assert.equal(relation.collectionId, '')
    assert.equal(relation.maxSelect, 1)
    assert.equal(relation.cascadeDelete, false)

    const auto = createField('autodate', 'publishedAt')
    assert.equal(auto.onCreate, true)
    assert.equal(auto.onUpdate, false)

    assert.equal(fieldTypeLabel('editor'), 'Rich text')
    assert.equal(fieldTypeLabel('legacy'), 'legacy')
  })

  it('parses and renders list fields', () => {
    assert.deepEqual(parseListText(' draft \n\n published \n'), ['draft', 'published'])
    assert.equal(listText(['a', 'b']), 'a\nb')
  })

  it('replaces field type while preserving common properties', () => {
    const original = createField('text', 'status')
    original.id = 'f1'
    original.required = true
    original.hidden = true
    original.indexed = true
    const replaced = replaceFieldType(original, 'email')
    assert.equal(replaced.clientKey, original.clientKey)
    assert.equal(replaced.name, 'status')
    assert.equal(replaced.id, 'f1')
    assert.equal(replaced.required, true)
    assert.equal(replaced.hidden, true)
    assert.equal(replaced.type, 'email')
    assert.equal(replaced.indexed, true)
    assert.equal(replaced.pattern, undefined)
    const unindexable = replaceFieldType(original, 'json')
    assert.equal(unindexable.indexed, undefined)
  })

  it('decides which fields can be indexed', () => {
    assert.equal(canIndexField({ name: 'title', type: 'text' }), true)
    assert.equal(canIndexField({ name: 'meta', type: 'json' }), false)
    assert.equal(canIndexField({ name: 'tags', type: 'select', maxSelect: 1 }), true)
    assert.equal(canIndexField({ name: 'tags', type: 'select', maxSelect: 2 }), false)
    assert.equal(canIndexField({ name: 'author', type: 'relation', maxSelect: 1 }), true)
    assert.equal(canIndexField({ name: 'authors', type: 'relation', maxSelect: 3 }), false)
  })

  it('normalizes editable fields and duplicates without server ids', () => {
    const normalized = editableField({
      id: 'f_tags',
      name: 'tags',
      type: 'select',
      values: ['a', 'b'],
      maxSelect: 2,
    })
    assert.equal(normalized.clientKey, 'field-f_tags')
    assert.deepEqual(normalized.values, ['a', 'b'])
    assert.equal(normalized.minSelect, 0)

    const copy = duplicateField({
      id: 'f_author',
      name: 'author',
      type: 'relation',
      collectionId: 'col_people',
      maxSelect: 1,
    })
    assert.equal(copy.id, undefined)
    assert.equal(copy.system, undefined)
    assert.equal(copy.collectionId, 'col_people')
    assert.notEqual(copy.clientKey, 'field-f_author')
  })

  it('builds payloads without client keys and sanitizes indexing', () => {
    const text = createField('text', ' title ')
    text.indexed = true
    const json = createField('json', 'meta')
    json.indexed = true
    const payload = toFieldPayload(text)
    assert.equal(payload.name, 'title')
    assert.equal(payload.indexed, true)
    assert.equal('clientKey' in payload, false)

    const jsonPayload = toFieldPayload(json)
    assert.equal('indexed' in jsonPayload, false)

    const system = editableField({
      id: 'f_id',
      name: 'id',
      type: 'text',
      system: true,
      primaryKey: true,
      indexed: true,
    })
    const systemPayload = toFieldPayload(system)
    assert.equal(systemPayload.indexed, true)
    assert.equal(systemPayload.system, true)
  })

  it('validates user fields but skips system fields', () => {
    const fields = [
      editableField({ id: 'sys', name: 'id', type: 'text', system: true }),
      createField('text', ''),
      createField('text', 'bad name'),
      createField('relation', 'author'),
      createField('select', 'tags'),
    ]
    fields[4].values = ['a', 'b']
    fields[4].maxSelect = 2
    fields[4].minSelect = 3
    const errors = validateFields(fields)
    assert.equal(errors[fields[0].clientKey], undefined)
    assert.match(errors[fields[1].clientKey], /Enter a field name/)
    assert.match(errors[fields[2].clientKey], /Use letters, numbers and underscores/)
    assert.match(errors[fields[3].clientKey], /Select a target collection/)
    assert.match(errors[fields[4].clientKey], /Min select must be between 0 and max select/)

    const duplicate = createField('text', 'title')
    const validFields = [createField('text', 'title'), duplicate, createField('email', 'expand')]
    const duplicateErrors = validateFields(validFields)
    assert.match(duplicateErrors[duplicate.clientKey], /Duplicate field name/)
    assert.match(duplicateErrors[validFields[2].clientKey], /reserved/)
  })

  it('rejects system field names and empty select options', () => {
    const userID = createField('text', 'id')
    const systemID = editableField({ id: 'sys', name: 'id', type: 'text', system: true })
    const fromFields = validateFields([systemID, userID])
    assert.match(fromFields[userID.clientKey], /reserved/)

    const authEmail = createField('email', 'email')
    const reserved = validateFields([authEmail], ['email', 'id'])
    assert.match(reserved[authEmail.clientKey], /reserved/)

    const select = createField('select', 'status')
    const selectErrors = validateFields([select])
    assert.match(selectErrors[select.clientKey], /at least one option/)
  })
})
