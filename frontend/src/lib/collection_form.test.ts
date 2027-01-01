import assert from 'node:assert/strict'
import { describe, it } from 'vitest'
import { createField, editableField } from './collection_field_types'
import {
  buildCreatePayload,
  buildUpdatePayload,
  detectDestructiveChanges,
  duplicateCollectionForm,
  validateCollectionForm,
} from './collection_form'
import { emptyAuthOptions } from './auth_options'
import { emptyRules, rulesFromCollection, rulesPayload, validateRules } from './collection_rules'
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
  it('maps collection rules preserving null, public and expression semantics', () => {
    const rules = rulesFromCollection(baseCollection)
    assert.deepEqual(rules.listRule, { mode: 'public', expression: '' })
    assert.deepEqual(rules.viewRule, { mode: 'locked', expression: '' })
    assert.deepEqual(rules.createRule, { mode: 'expression', expression: '@request.auth.id != ""' })
    const payload = rulesPayload(rules)
    assert.equal(payload.listRule, '')
    assert.equal(payload.viewRule, null)
    assert.equal(payload.createRule, '@request.auth.id != ""')
    const empty = emptyRules()
    for (const key of ['listRule', 'viewRule', 'createRule', 'updateRule', 'deleteRule'] as const) {
      assert.deepEqual(empty[key], { mode: 'locked', expression: '' })
    }
  })

  it('requires an expression for expression rules and never defaults unlocked to public', () => {
    const rules = emptyRules()
    rules.listRule = { mode: 'expression', expression: '   ' }
    assert.match(
      validateRules(rules).listRule ?? '',
      /Enter a filter expression or choose Public access/,
    )
    assert.equal(rulesPayload(rules).listRule, '   ')
    rules.listRule = { mode: 'public', expression: '' }
    assert.equal(validateRules(rules).listRule, undefined)
    assert.equal(rulesPayload(rules).listRule, '')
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

  it('validates collection names, reserved system names and system renames', () => {
    const form = {
      name: 'posts',
      type: 'base' as const,
      fields: [],
      rules: emptyRules(),
      auth: emptyAuthOptions(),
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
        { ...form, name: '_superusers' },
        { exists: false, isSystem: false, originalName: '' },
      ).nameError,
      /reserved/,
    )
    assert.equal(
      validateCollectionForm(
        { ...form, name: '_superusers', type: 'auth' },
        { exists: true, isSystem: true, originalName: '_superusers' },
      ).nameError,
      '',
    )
    assert.match(
      validateCollectionForm(
        { ...form, name: 'renamed' },
        { exists: true, isSystem: true, originalName: '_superusers' },
      ).nameError,
      /cannot be changed/,
    )

    const baseEmail = createField('email', 'email')
    const baseResult = validateCollectionForm(
      { ...form, fields: [baseEmail] },
      { exists: false, isSystem: false, originalName: '' },
    )
    assert.deepEqual(baseResult.fieldErrors, {})

    const authEmail = validateCollectionForm(
      { ...form, type: 'auth', fields: [createField('email', 'email')] },
      { exists: false, isSystem: false, originalName: '' },
    )
    assert.equal(Object.keys(authEmail.fieldErrors).length, 1)
  })

  it('detects removed fields and type changes for destructive save confirmation', () => {
    const first = createField('text', 'title')
    first.id = 'f_title'
    const second = createField('text', 'status')
    second.id = 'f_status'
    const original = [
      { id: 'f_title', name: 'title', type: 'text' },
      { id: 'f_status', name: 'status', type: 'text' },
    ]
    assert.equal(detectDestructiveChanges(original, [first, second]), null)

    const changed = createField('number', 'status')
    changed.id = 'f_status'
    const typeChanges = detectDestructiveChanges(original, [first, changed])
    assert.deepEqual(typeChanges, {
      removed: [],
      typeChanged: [{ name: 'status', from: 'text', to: 'number' }],
    })

    const removed = detectDestructiveChanges(original, [first])
    assert.deepEqual(removed, {
      removed: ['status'],
      typeChanged: [],
    })

    const renamed = createField('text', 'headline')
    const renamedChanges = detectDestructiveChanges(original, [renamed, second])
    assert.deepEqual(renamedChanges, { removed: ['title'], typeChanged: [] })
  })
})
