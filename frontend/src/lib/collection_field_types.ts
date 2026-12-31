import type { CollectionField } from './collections'

export interface EditableField extends CollectionField {
  clientKey: string
}

export const FIELD_TYPES = [
  { value: 'text', label: 'Text' },
  { value: 'editor', label: 'Rich text' },
  { value: 'email', label: 'Email' },
  { value: 'url', label: 'URL' },
  { value: 'number', label: 'Number' },
  { value: 'bool', label: 'Boolean' },
  { value: 'date', label: 'Date' },
  { value: 'autodate', label: 'Auto date' },
  { value: 'select', label: 'Select' },
  { value: 'json', label: 'JSON' },
  { value: 'file', label: 'File' },
  { value: 'relation', label: 'Relation' },
  { value: 'password', label: 'Password' },
] as const

export type FieldType = (typeof FIELD_TYPES)[number]['value']

const INDEXABLE_TYPES: Record<string, true> = {
  text: true,
  editor: true,
  email: true,
  url: true,
  number: true,
  bool: true,
  date: true,
  select: true,
  relation: true,
}

let keySequence = 0

function nextKey(): string {
  keySequence += 1
  return `new-${keySequence}`
}

function numberOrDefault(raw: unknown, fallback: number): number {
  if (typeof raw === 'number' && Number.isFinite(raw)) {
    return raw
  }
  return fallback
}

function stringArray(raw: unknown): string[] {
  if (!Array.isArray(raw)) {
    return []
  }
  return raw.map((item) => String(item))
}

export function parseListText(value: string): string[] {
  const out: string[] = []
  for (const line of value.split('\n')) {
    const trimmed = line.trim()
    if (trimmed !== '') {
      out.push(trimmed)
    }
  }
  return out
}

export function listText(value: unknown): string {
  const items = stringArray(value)
  return items.join('\n')
}

export function fieldTypeLabel(type: string): string {
  const match = FIELD_TYPES.find((entry) => entry.value === type)
  if (match) {
    return match.label
  }
  return type
}

export function createField(type: string, name = '', id?: string): EditableField {
  const field: EditableField = {
    clientKey: nextKey(),
    name,
    type,
    required: false,
    hidden: false,
    presentable: false,
  }
  if (id) {
    field.id = id
  }
  switch (type) {
    case 'text':
      field.min = 0
      field.max = 0
      field.pattern = ''
      field.autogeneratePattern = ''
      break
    case 'editor':
      field.min = 0
      field.max = 0
      break
    case 'number':
      field.min = 0
      field.max = 0
      break
    case 'autodate':
      field.onCreate = true
      field.onUpdate = false
      break
    case 'select':
      field.values = []
      field.maxSelect = 1
      field.minSelect = 0
      break
    case 'file':
      field.maxSelect = 1
      field.maxSize = 0
      field.mimeTypes = []
      field.thumbs = []
      field.protected = false
      break
    case 'relation':
      field.collectionId = ''
      field.maxSelect = 1
      field.minSelect = 0
      field.cascadeDelete = false
      field.displayFields = []
      break
    case 'password':
      field.min = 8
      field.max = 71
      field.cost = 0
      break
  }
  return field
}

export function editableField(raw: CollectionField): EditableField {
  const field: EditableField = {
    ...raw,
    clientKey: raw.id ? `field-${raw.id}` : nextKey(),
  }
  switch (field.type) {
    case 'select':
      field.values = stringArray(raw.values)
      field.maxSelect = numberOrDefault(raw.maxSelect, 1)
      field.minSelect = numberOrDefault(raw.minSelect, 0)
      break
    case 'file':
      field.maxSelect = numberOrDefault(raw.maxSelect, 1)
      field.maxSize = numberOrDefault(raw.maxSize, 0)
      field.mimeTypes = stringArray(raw.mimeTypes)
      field.thumbs = stringArray(raw.thumbs)
      field.protected = Boolean(raw.protected)
      break
    case 'relation':
      field.collectionId = typeof raw.collectionId === 'string' ? raw.collectionId : ''
      field.maxSelect = numberOrDefault(raw.maxSelect, 1)
      field.minSelect = numberOrDefault(raw.minSelect, 0)
      field.cascadeDelete = Boolean(raw.cascadeDelete)
      field.displayFields = stringArray(raw.displayFields)
      break
  }
  return field
}

export function duplicateField(raw: CollectionField): EditableField {
  const cloned = editableField(raw)
  delete cloned.id
  delete cloned.system
  cloned.clientKey = nextKey()
  return cloned
}

export function replaceFieldType(field: EditableField, nextType: string): EditableField {
  const replacement = createField(nextType, field.name, field.id)
  replacement.clientKey = field.clientKey
  replacement.required = Boolean(field.required)
  replacement.hidden = Boolean(field.hidden)
  replacement.presentable = Boolean(field.presentable)
  if (field.indexed && canIndexField(replacement)) {
    replacement.indexed = true
  }
  return replacement
}

export function canIndexField(field: CollectionField): boolean {
  if (!INDEXABLE_TYPES[field.type]) {
    return false
  }
  if (field.type === 'select' || field.type === 'relation') {
    return numberOrDefault(field.maxSelect, 1) <= 1
  }
  return true
}
