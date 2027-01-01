import type { CollectionField, CollectionRecord } from './collections'
import type { RecordItem } from './records'

const STRING_FILTER_TYPES: Record<string, true> = {
  text: true,
  email: true,
  url: true,
  editor: true,
  select: true,
}

const HIDDEN_FORM_FIELDS: Record<string, true> = {
  id: true,
  tokenKey: true,
  created: true,
  updated: true,
  collectionId: true,
  collectionName: true,
  expand: true,
}

export function fieldMaxSelect(field: CollectionField): number {
  const raw = Number(field.maxSelect ?? 1)
  if (!Number.isFinite(raw) || raw < 1) {
    return 1
  }
  return Math.floor(raw)
}

export function isMultiValueField(field: CollectionField): boolean {
  return fieldMaxSelect(field) > 1
}

export function escapeFilterString(value: string): string {
  return value
    .replace(/\\/g, '\\\\')
    .replace(/"/g, '\\"')
}

export function buildSearchFilter(search: string, fields: string[]): string {
  const term = search.trim()
  if (term === '') {
    return ''
  }
  const needle = escapeFilterString(term)
  const targets = fields.length > 0 ? fields : ['id']
  return targets.map((name) => `${name} ~ "${needle}"`).join(' || ')
}

export function searchableFieldNames(fields: CollectionField[]): string[] {
  const names = ['id']
  for (const field of fields) {
    if (field.name === 'id' || !STRING_FILTER_TYPES[field.type]) {
      continue
    }
    if (field.type === 'select' && fieldMaxSelect(field) > 1) {
      continue
    }
    names.push(field.name)
  }
  return names
}

export function combineFilters(searchExpr: string, filterExpr: string): string {
  const parts: string[] = []
  if (searchExpr.trim() !== '') {
    parts.push(`(${searchExpr.trim()})`)
  }
  if (filterExpr.trim() !== '') {
    parts.push(`(${filterExpr.trim()})`)
  }
  return parts.join(' && ')
}

export function relationExpandFields(fields: CollectionField[]): string[] {
  return fields
    .filter((field) => field.type === 'relation' && typeof field.collectionId === 'string')
    .map((field) => field.name)
}

export function formFields(collection: CollectionRecord): CollectionField[] {
  const fields = Array.isArray(collection.fields) ? collection.fields : []
  return fields.filter((field) => !HIDDEN_FORM_FIELDS[field.name] && field.type !== 'autodate')
}

export function tableColumnFields(collection: CollectionRecord): CollectionField[] {
  const fields = Array.isArray(collection.fields) ? collection.fields : []
  const out: CollectionField[] = [{ name: 'id', type: 'text', system: true }]
  for (const field of fields) {
    if (field.name === 'id' || field.name === 'tokenKey' || field.type === 'password') {
      continue
    }
    out.push(field)
  }
  out.push({ name: 'created', type: 'date', system: true })
  out.push({ name: 'updated', type: 'date', system: true })
  return out
}

export function defaultColumns(collection: CollectionRecord): string[] {
  const fields = Array.isArray(collection.fields) ? collection.fields : []
  const userFields = fields
    .filter(
      (field) =>
        !field.hidden &&
        field.name !== 'id' &&
        field.name !== 'password' &&
        field.type !== 'password' &&
        field.type !== 'autodate',
    )
    .slice(0, 4)
    .map((field) => field.name)
  return ['id', ...userFields]
}

export function recordFieldString(value: unknown): string {
  if (value === null || value === undefined) {
    return ''
  }
  if (typeof value === 'string') {
    return value
  }
  if (typeof value === 'number' || typeof value === 'boolean') {
    return String(value)
  }
  return JSON.stringify(value)
}

export function stringListValue(value: unknown): string[] {
  if (Array.isArray(value)) {
    return value.map((item) => String(item))
  }
  if (typeof value === 'string' && value !== '') {
    return [value]
  }
  return []
}

export function hasProtectedFileValues(
  fields: CollectionField[],
  record: RecordItem | null,
): boolean {
  if (!record) {
    return false
  }
  return fields.some((field) => {
    if (field.type !== 'file' || !field.protected) {
      return false
    }
    return stringListValue(record[field.name]).length > 0
  })
}
