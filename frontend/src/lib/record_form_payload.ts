import type { CollectionField, CollectionRecord } from './collections'
import { fromDateTimeInput } from './record_format'
import type { RecordFormValue, RecordFormValues } from './record_form'
import { fieldMaxSelect, formFields, recordFieldString, stringListValue } from './record_values'
import type { RecordSubmission } from './records'

export interface RecordFormBuildResult {
  submission: RecordSubmission | null
  errors: Record<string, string>
}

interface PendingUpload {
  key: string
  file: File
}

interface RecordSubmitOptions {
  creating: boolean
}

interface PartialFileField {
  removed?: unknown
  files?: unknown
}

function isMulti(field: CollectionField): boolean {
  return fieldMaxSelect(field) > 1
}

function fileState(value: RecordFormValue | undefined): {
  removed: string[]
  files: File[]
} {
  if (value && typeof value === 'object' && !Array.isArray(value)) {
    const state = value as PartialFileField
    return {
      removed: Array.isArray(state.removed) ? state.removed.map(String) : [],
      files: Array.isArray(state.files) ? [...(state.files as File[])] : [],
    }
  }
  return { removed: [], files: [] }
}

function encodeField(
  field: CollectionField,
  value: RecordFormValue,
  payload: Record<string, unknown>,
  errors: Record<string, string>,
): void {
  switch (field.type) {
    case 'number': {
      const raw = recordFieldString(value)
        .trim()
      if (raw === '') {
        payload[field.name] = null
        return
      }
      const parsed = Number(raw)
      if (!Number.isFinite(parsed)) {
        errors[field.name] = 'Must be a number.'
        return
      }
      payload[field.name] = parsed
      return
    }
    case 'bool':
      payload[field.name] = value === true
      return
    case 'json': {
      const raw = recordFieldString(value)
        .trim()
      if (raw === '') {
        payload[field.name] = null
        return
      }
      try {
        payload[field.name] = JSON.parse(raw)
      } catch {
        errors[field.name] = 'Must be valid JSON.'
      }
      return
    }
    case 'date': {
      const raw = recordFieldString(value)
      if (raw.trim() === '') {
        payload[field.name] = null
        return
      }
      const iso = fromDateTimeInput(raw)
      if (iso === null) {
        errors[field.name] = 'Must be a valid date.'
        return
      }
      payload[field.name] = iso
      return
    }
    case 'select':
    case 'relation': {
      if (isMulti(field)) {
        const list = stringListValue(value)
        payload[field.name] = list.length > 0 ? list : []
      } else {
        const single = recordFieldString(value)
        payload[field.name] = single === '' ? null : single
      }
      return
    }
    default:
      payload[field.name] = recordFieldString(value)
  }
}

function appendFormValue(form: FormData, key: string, value: unknown, fieldType: string): void {
  if (fieldType === 'json') {
    form.append(key, JSON.stringify(value ?? null))
    return
  }
  if (value === null || value === undefined) {
    form.append(key, '')
    return
  }
  if (Array.isArray(value)) {
    if (value.length === 0) {
      form.append(key, '')
      return
    }
    for (const item of value) {
      form.append(key, String(item))
    }
    return
  }
  if (typeof value === 'object') {
    form.append(key, JSON.stringify(value))
    return
  }
  form.append(key, String(value))
}

function buildFormData(
  collection: CollectionRecord,
  payload: Record<string, unknown>,
  uploads: PendingUpload[],
): FormData {
  const form = new FormData()
  const types: Record<string, string> = {}
  for (const field of formFields(collection)) {
    types[field.name] = field.type
  }
  for (const [key, value] of Object.entries(payload)) {
    const base = key.replace(/^[+-]|[+-]$/g, '')
    appendFormValue(form, key, value, types[base] ?? 'text')
  }
  for (const upload of uploads) {
    form.append(upload.key, upload.file, upload.file.name)
  }
  return form
}

export function buildRecordSubmission(
  collection: CollectionRecord,
  values: RecordFormValues,
  options: RecordSubmitOptions,
): RecordFormBuildResult {
  const errors: Record<string, string> = {}
  const payload: Record<string, unknown> = {}
  const uploads: PendingUpload[] = []

  for (const field of formFields(collection)) {
    const value = values[field.name] ?? null
    if (field.type === 'password') {
      const password = recordFieldString(value)
      if (password !== '') {
        payload[field.name] = password
        payload.passwordConfirm = password
      }
      continue
    }
    if (field.type === 'file') {
      const state = fileState(value)
      if (!options.creating && state.removed.length > 0) {
        payload[`${field.name}-`] = [...state.removed]
      }
      const key = options.creating ? field.name : `${field.name}+`
      for (const file of state.files) {
        uploads.push({ key, file })
      }
      continue
    }
    encodeField(field, value, payload, errors)
  }

  if (uploads.length > 0) {
    return {
      submission: { formData: buildFormData(collection, payload, uploads) },
      errors,
    }
  }
  return { submission: { body: payload }, errors }
}
