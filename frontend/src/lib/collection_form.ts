import { toFieldPayload, validateFields } from './collection_fields'
import { duplicateField, editableField, type EditableField } from './collection_field_types'
import { emptyRules, rulesFromCollection, rulesPayload, type RulesMap } from './collection_rules'
import type { CollectionRecord, CollectionType } from './collections'

export interface CollectionFormState {
  name: string
  type: CollectionType
  fields: EditableField[]
  rules: RulesMap
}

export interface CollectionFormValidation {
  nameError: string
  typeError: string
  fieldErrors: Record<string, string>
}

const COLLECTION_NAME_PATTERN = /^[A-Za-z0-9_]+$/

function formType(raw: unknown): CollectionType {
  if (raw === 'auth') {
    return 'auth'
  }
  return 'base'
}

function sourceFields(collection: CollectionRecord): EditableField[] {
  if (!Array.isArray(collection.fields)) {
    return []
  }
  return collection.fields.map((field) => editableField(field))
}

export function newCollectionForm(): CollectionFormState {
  return {
    name: '',
    type: 'base',
    fields: [],
    rules: emptyRules(),
  }
}

export function collectionToForm(collection: CollectionRecord): CollectionFormState {
  return {
    name: typeof collection.name === 'string' ? collection.name : '',
    type: formType(collection.type),
    fields: sourceFields(collection),
    rules: rulesFromCollection(collection),
  }
}

function duplicateName(name: string): string {
  const base = name.replace(/^_+/, '')
  return `${base || 'collection'}_copy`
}

export function duplicateCollectionForm(collection: CollectionRecord): CollectionFormState {
  const fields: EditableField[] = []
  if (Array.isArray(collection.fields)) {
    for (const raw of collection.fields) {
      if (!raw.system) {
        fields.push(duplicateField(raw))
      }
    }
  }
  return {
    name: duplicateName(typeof collection.name === 'string' ? collection.name : ''),
    type: formType(collection.type),
    fields,
    rules: rulesFromCollection(collection),
  }
}

export function buildCreatePayload(form: CollectionFormState): Record<string, unknown> {
  const fields: Record<string, unknown>[] = []
  for (const field of form.fields) {
    if (!field.system) {
      fields.push(toFieldPayload(field))
    }
  }
  return {
    name: form.name.trim(),
    type: form.type,
    fields,
    ...rulesPayload(form.rules),
  }
}

export function buildUpdatePayload(form: CollectionFormState): Record<string, unknown> {
  const fields: Record<string, unknown>[] = []
  for (const field of form.fields) {
    fields.push(toFieldPayload(field))
  }
  return {
    name: form.name.trim(),
    fields,
    ...rulesPayload(form.rules),
  }
}

export interface ValidateFormOptions {
  exists: boolean
  isSystem: boolean
  originalName: string
}

export function validateCollectionForm(
  form: CollectionFormState,
  options: ValidateFormOptions,
): CollectionFormValidation {
  const result: CollectionFormValidation = {
    nameError: '',
    typeError: '',
    fieldErrors: {},
  }
  const name = form.name.trim()
  if (name === '') {
    result.nameError = 'Enter a collection name.'
  } else if (!COLLECTION_NAME_PATTERN.test(name)) {
    result.nameError = 'Use only letters, numbers and underscores.'
  } else if (name.startsWith('_') && name !== '_superusers') {
    result.nameError = 'Collection names starting with an underscore are reserved.'
  } else if (options.isSystem && name !== options.originalName) {
    result.nameError = 'System collection names cannot be changed.'
  }
  if (form.type !== 'base' && form.type !== 'auth') {
    result.typeError = 'Choose a supported collection type.'
  }
  result.fieldErrors = validateFields(form.fields)
  return result
}
