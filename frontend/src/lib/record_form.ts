import type { CollectionField, CollectionRecord } from './collections'
import { toDateTimeInput } from './record_format'
import { fieldMaxSelect, formFields, recordFieldString, stringListValue } from './record_values'
import type { RecordItem } from './records'

export interface FileFieldState {
  existing: string[]
  removed: string[]
  files: File[]
}

export type RecordFormValue = string | boolean | string[] | FileFieldState | null
export type RecordFormValues = Record<string, RecordFormValue>

function isMulti(field: CollectionField): boolean {
  return fieldMaxSelect(field) > 1
}

function recordFileState(value: unknown): FileFieldState {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    const state = value as Partial<FileFieldState>
    return {
      existing: Array.isArray(state.existing) ? state.existing.map(String) : [],
      removed: Array.isArray(state.removed) ? state.removed.map(String) : [],
      files: Array.isArray(state.files) ? [...state.files] : [],
    }
  }
  return { existing: [], removed: [], files: [] }
}

function initialValue(field: CollectionField, record: RecordItem | null): RecordFormValue {
  const raw = record ? record[field.name] : undefined
  switch (field.type) {
    case 'file':
      return { existing: stringListValue(raw), removed: [], files: [] }
    case 'number':
      return typeof raw === 'number' ? String(raw) : ''
    case 'bool':
      return raw === true
    case 'json':
      return raw === null || raw === undefined ? '' : JSON.stringify(raw, null, 2)
    case 'date':
      return toDateTimeInput(raw)
    case 'password':
      return ''
    case 'select':
    case 'relation':
      return isMulti(field) ? stringListValue(raw) : (stringListValue(raw)[0] ?? '')
    default:
      return recordFieldString(raw)
  }
}

export function recordToForm(
  collection: CollectionRecord,
  record: RecordItem | null,
): RecordFormValues {
  const values: RecordFormValues = {}
  for (const field of formFields(collection)) {
    values[field.name] = initialValue(field, record)
  }
  return values
}

export function recordFormSnapshot(collection: CollectionRecord, values: RecordFormValues): string {
  const snapshot: Record<string, unknown> = {}
  for (const field of formFields(collection)) {
    const value = values[field.name]
    if (field.type === 'file') {
      const state = recordFileState(value)
      snapshot[field.name] = {
        existing: state.existing,
        removed: state.removed,
        files: state.files.map((file) => `${file.name}:${file.size}:${file.lastModified}`),
      }
    } else {
      snapshot[field.name] = value
    }
  }
  return JSON.stringify(snapshot)
}

export function fileStateOf(value: RecordFormValue | undefined): FileFieldState {
  return recordFileState(value)
}
