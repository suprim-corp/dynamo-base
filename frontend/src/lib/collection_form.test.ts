import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import { editableField } from './collection_field_types'
import {
  buildCreatePayload,
  buildUpdatePayload,
  duplicateCollectionForm,
  validateCollectionForm,
} from './collection_form'
import { emptyRules, rulesFromCollection, rulesPayload } from './collection_rules'
import type { CollectionRecord } from './collections'

const baseCollection: CollectionRecord = {
  id: 'col_posts',
  name: 'posts',
  type: 'base',
  listRule: '',
  viewRule: null,
  createRule: '@request.auth.id != ""',
  updateRule: null,
  deleteRule: null,
  fields: [
    { id: 'f_id', name: 'id', type: 'text', system: true, primaryKey: true },
    { id: 'f_title', name: 'title', type: 'text', required: true, indexed: true },
  ],
}

describe('collection rules and form helpers', () => {
  it('maps collection rules preserving null and empty semantics', () => {
    const rules = rulesFromCollection(baseCollection)
    assert.equal(rules.listRule, '')
    assert.equal(rules.viewRule, null)
    assert.equal(rules.createRule, '@request.auth.id != ""')
    const payload = rulesPayload(rules)
    assert.equal(payload.listRule, '')
    assert.equal(payload.viewRule, null)
    assert.deepEqual(emptyRules(), {
      listRule: null,
      viewRule: null,
      createRule: null,
      updateRule: null,
      deleteRule: null,
    })
  })

  it('builds create and update payloads with the right fields', () => {
    const createForm = duplicateCollectionForm(baseCollection)
    const createPayload = buildCreatePayload(createForm)
    assert.equal(createPayload.name, 'posts_copy')
    assert.equal(createPayload.type, 'base')
    assert.equal(createPayload.listRule, '')
    const createFields = createPayload.fields as Record<string, unknown>[]
    assert.equal(createFields.length, 1)
    assert.equal(createFields[0].name, 'title')
    assert.equal(createFields[0].id, undefined)

    const updateForm = duplicateCollectionForm(baseCollection)
    const systemField = editableField(baseCollection.fields![0])
    updateForm.fields = [systemField, ...updateForm.fields]
    const updatePayload = buildUpdatePayload(updateForm)
    const updateFields = updatePayload.fields as Record<string, unknown>[]
    assert.equal(updateFields.length, 2)
    assert.equal(updateFields[0].name, 'id')
    assert.equal(updateFields[0].system, true)
    assert.equal(updateFields[1].name, 'title')
  })

  it('duplicates system and underscore collection names safely', () => {
    const authSystem: CollectionRecord = {
      id: 'pbc_superusers',
      name: '_superusers',
      type: 'auth',
      system: true,
      fields: [{ id: 'p1', name: 'id', type: 'text', system: true }],
    }
    const form = duplicateCollectionForm(authSystem)
    assert.equal(form.name, 'superusers_copy')
    assert.equal(form.type, 'auth')
    assert.equal(form.fields.length, 0)
  })

  it('validates collection names and system renames', () => {
    const form = {
      name: 'posts',
      type: 'base' as const,
      fields: [],
      rules: emptyRules(),
    }
    assert.equal(
      validateCollectionForm(form, { exists: false, isSystem: false, originalName: '' }).nameError,
      '',
    )
    assert.match(
      validateCollectionForm(
        { ...form, name: 'bad name' },
        { exists: false, isSystem: false, originalName: '' },
      ).nameError,
      /letters, numbers and underscores/,
    )
    assert.match(
      validateCollectionForm(
        { ...form, name: '_hidden' },
        { exists: false, isSystem: false, originalName: '' },
      ).nameError,
      /reserved/,
    )
    assert.match(
      validateCollectionForm(
        { ...form, name: 'renamed' },
        { exists: true, isSystem: true, originalName: '_superusers' },
      ).nameError,
      /cannot be changed/,
    )
  })
})
