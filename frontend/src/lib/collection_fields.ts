import type { EditableField } from './collection_field_types'
import { canIndexField } from './collection_field_types'

const NUMERIC_KEYS = ['min', 'max', 'cost', 'maxSelect', 'minSelect', 'maxSize']
const RESERVED_NAMES: Record<string, true> = {
  collectionId: true,
  collectionName: true,
  expand: true,
}
const FIELD_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/

export function toFieldPayload(field: EditableField): Record<string, unknown> {
  const out: Record<string, unknown> = {}
  for (const [key, value] of Object.entries(field)) {
    if (key === 'clientKey' || value === undefined) {
      continue
    }
    out[key] = Array.isArray(value) ? [...value] : value
  }
  if (typeof out.name === 'string') {
    out.name = out.name.trim()
  }
  for (const key of NUMERIC_KEYS) {
    if (!(key in out)) {
      continue
    }
    const value = typeof out[key] === 'number' ? out[key] : Number(out[key])
    if (!Number.isFinite(value)) {
      delete out[key]
    } else {
      out[key] = value
    }
  }
  if (field.type === 'select' || field.type === 'file' || field.type === 'relation') {
    if (!('maxSelect' in out)) {
      out.maxSelect = 1
    }
    if (!('minSelect' in out)) {
      out.minSelect = 0
    }
  }
  if (!field.system) {
    if (canIndexField(field)) {
      out.indexed = Boolean(field.indexed)
    } else {
      delete out.indexed
    }
  }
  return out
}

function selectValues(field: EditableField): string[] {
  if (!Array.isArray(field.values)) {
    return []
  }
  const values: string[] = []
  for (const value of field.values) {
    const text = String(value)
    const trimmed = text.trim()
    if (trimmed !== '') {
      values.push(trimmed)
    }
  }
  return values
}

export function validateFields(
  fields: EditableField[],
  reservedNames: string[] = [],
): Record<string, string> {
  const errors: Record<string, string> = {}
  const systemNames = new Set<string>()
  for (const field of fields) {
    if (field.system) {
      const raw = String(field.name ?? '')
      systemNames.add(raw.trim())
    }
  }
  const seen = new Set<string>()
  for (const field of fields) {
    if (field.system) {
      continue
    }
    const rawName = String(field.name ?? '')
    const name = rawName.trim()
    if (name === '') {
      errors[field.clientKey] = 'Enter a field name.'
      continue
    }
    if (!FIELD_NAME_PATTERN.test(name)) {
      errors[field.clientKey] =
        'Use letters, numbers and underscores; start with a letter or underscore.'
      continue
    }
    if (RESERVED_NAMES[name] || systemNames.has(name) || reservedNames.includes(name)) {
      errors[field.clientKey] = `The field name "${name}" is reserved.`
      continue
    }
    if (seen.has(name)) {
      errors[field.clientKey] = `Duplicate field name "${name}".`
      continue
    }
    seen.add(name)

    if (field.type === 'relation') {
      if (typeof field.collectionId !== 'string' || field.collectionId.trim() === '') {
        errors[field.clientKey] = 'Select a target collection for this relation.'
        continue
      }
    }
    if (field.type === 'select') {
      if (selectValues(field).length === 0) {
        errors[field.clientKey] = 'Add at least one option for this select field.'
        continue
      }
    }
    if (field.type === 'relation' || field.type === 'select') {
      const maxSelect = Number(field.maxSelect)
      const minSelect = Number(field.minSelect ?? 0)
      if (!Number.isInteger(maxSelect) || maxSelect < 1) {
        errors[field.clientKey] = 'Max select must be a whole number of at least 1.'
        continue
      }
      if (!Number.isInteger(minSelect) || minSelect < 0 || minSelect > maxSelect) {
        errors[field.clientKey] = 'Min select must be between 0 and max select.'
        continue
      }
    }
    if (field.type === 'file') {
      const maxSelect = Number(field.maxSelect ?? 1)
      const maxSize = Number(field.maxSize ?? 0)
      if (!Number.isInteger(maxSelect) || maxSelect < 0) {
        errors[field.clientKey] = 'Max files must be a whole number of at least 0.'
        continue
      }
      if (!Number.isInteger(maxSize) || maxSize < 0) {
        errors[field.clientKey] = 'Max file size must be a whole number of at least 0.'
        continue
      }
    }
  }
  return errors
}
