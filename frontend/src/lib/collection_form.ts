import {
  authOptionsFromCollection,
  emptyAuthOptions,
  supportsOAuth2,
  type AuthOptionsState,
} from './auth_options'
import { authOptionsPayload, validateAuthOptions } from './auth_options_payload'
import { toFieldPayload, validateFields } from './collection_fields'
import { duplicateField, editableField, type EditableField } from './collection_field_types'
import {
  emptyRules,
  rulesFromCollection,
  rulesPayload,
  validateRules,
  type RulesMap,
} from './collection_rules'
import type { CollectionRecord, CollectionType, RuleKey } from './collections'

export interface CollectionFormState {
  name: string
  type: CollectionType
  fields: EditableField[]
  rules: RulesMap
  auth: AuthOptionsState
}

export interface CollectionFormValidation {
  nameError: string
  typeError: string
  fieldErrors: Record<string, string>
  ruleErrors: Partial<Record<RuleKey, string>>
  authErrors: Record<string, string>
}

export interface SaveResult {
  id: string
  created: boolean
}

export interface OriginalFieldInfo {
  name: string
  type: string
}

export interface FieldTypeChange {
  name: string
  from: string
  to: string
}

export interface DestructiveChanges {
  removed: string[]
  typeChanged: FieldTypeChange[]
}

const COLLECTION_NAME_PATTERN = /^[A-Za-z0-9_]+$/
const BASE_SYSTEM_FIELDS = ['id']
const AUTH_SYSTEM_FIELDS = ['id', 'password', 'tokenKey', 'email', 'emailVisibility', 'verified']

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

export function reservedSystemFields(type: CollectionType): string[] {
  if (type === 'auth') {
    return AUTH_SYSTEM_FIELDS
  }
  return BASE_SYSTEM_FIELDS
}

export function newCollectionForm(): CollectionFormState {
  return {
    name: '',
    type: 'base',
    fields: [],
    rules: emptyRules(),
    auth: emptyAuthOptions(),
  }
}

export function collectionToForm(collection: CollectionRecord): CollectionFormState {
  return {
    name: typeof collection.name === 'string' ? collection.name : '',
    type: formType(collection.type),
    fields: sourceFields(collection),
    rules: rulesFromCollection(collection),
    auth: authOptionsFromCollection(collection),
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
    auth: authOptionsFromCollection(collection),
  }
}

function authPayload(form: CollectionFormState): Record<string, unknown> {
  if (form.type !== 'auth') {
    return {}
  }
  return authOptionsPayload(form.auth, supportsOAuth2(form.name))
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
    ...authPayload(form),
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
    ...authPayload(form),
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
    ruleErrors: validateRules(form.rules),
    authErrors:
      form.type === 'auth' ? validateAuthOptions(form.auth, supportsOAuth2(form.name)) : {},
  }
  const name = form.name.trim()
  const existingSuperusers =
    options.exists && options.isSystem && options.originalName === '_superusers' && name === '_superusers'
  if (name === '') {
    result.nameError = 'Enter a collection name.'
  } else if (!COLLECTION_NAME_PATTERN.test(name)) {
    result.nameError = 'Use only letters, numbers and underscores.'
  } else if (name.startsWith('_') && !existingSuperusers) {
    result.nameError = 'Collection names starting with an underscore are reserved.'
  } else if (options.isSystem && name !== options.originalName) {
    result.nameError = 'System collection names cannot be changed.'
  }
  if (form.type !== 'base' && form.type !== 'auth') {
    result.typeError = 'Choose a supported collection type.'
  }
  result.fieldErrors = validateFields(form.fields, reservedSystemFields(form.type))
  return result
}

export function originalFieldInfo(fields: EditableField[]): OriginalFieldInfo[] {
  const out: OriginalFieldInfo[] = []
  for (const field of fields) {
    if (field.system) {
      continue
    }
    out.push({
      name: String(field.name ?? ''),
      type: field.type,
    })
  }
  return out
}

export function detectDestructiveChanges(
  original: OriginalFieldInfo[],
  current: EditableField[],
): DestructiveChanges | null {
  const currentByName = new Map<string, EditableField>()
  for (const field of current) {
    if (field.system) {
      continue
    }
    const name = String(field.name ?? '')
    currentByName.set(name.trim(), field)
  }
  const removed: string[] = []
  const typeChanged: FieldTypeChange[] = []
  for (const old of original) {
    const next = currentByName.get(old.name.trim())
    if (!next) {
      removed.push(old.name)
      continue
    }
    if (next.type !== old.type) {
      typeChanged.push({ name: old.name, from: old.type, to: next.type })
    }
  }
  if (removed.length === 0 && typeChanged.length === 0) {
    return null
  }
  return { removed, typeChanged }
}
