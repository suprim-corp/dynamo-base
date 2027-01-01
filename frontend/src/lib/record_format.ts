import type { CollectionField } from './collections'
import { recordFieldString, stringListValue } from './record_values'
import type { RecordItem } from './records'

export function recordLabel(
  record: Record<string, unknown> | null | undefined,
  displayFields: unknown = null,
): string {
  if (!record) {
    return ''
  }
  if (Array.isArray(displayFields)) {
    const labels = displayFields
      .map((name) => recordFieldString(record[String(name)]))
      .filter((value) => value !== '')
    if (labels.length > 0) {
      return labels.join(' — ')
    }
  }
  for (const key of ['email', 'name', 'title', 'slug']) {
    const value = recordFieldString(record[key])
    if (value !== '') {
      return value
    }
  }
  const id = recordFieldString(record.id)
  return id !== '' ? id : 'Unnamed record'
}

export function relationValueLabel(
  value: unknown,
  expanded: unknown,
  displayFields: unknown,
): string {
  if (Array.isArray(expanded)) {
    if (expanded.length > 15) {
      return `${expanded.length} records`
    }
    const labels = expanded.map((item) =>
      recordLabel(item as Record<string, unknown> | null, displayFields),
    )
    if (labels.length > 0) {
      return labels.join(', ')
    }
  }
  if (expanded && typeof expanded === 'object') {
    const label = recordLabel(expanded as Record<string, unknown>, displayFields)
    if (label !== '') {
      return label
    }
  }
  const ids = stringListValue(value)
  return ids.length > 0 ? ids.join(', ') : '—'
}

export function formatRecordValue(
  record: RecordItem,
  field: CollectionField | undefined,
): string {
  const name = field?.name ?? ''
  const value = record[name]
  if (value === null || value === undefined) {
    return '—'
  }
  if (field?.type === 'relation') {
    return relationValueLabel(value, record.expand?.[name], field.displayFields)
  }
  if (field?.type === 'bool') {
    return value === true ? 'Yes' : 'No'
  }
  if (field?.type === 'date' || field?.type === 'autodate') {
    const text = recordFieldString(value)
    if (text === '') {
      return '—'
    }
    const parsed = new Date(text)
    return Number.isNaN(parsed.getTime()) ? text : parsed.toLocaleString()
  }
  if (field?.type === 'file' || field?.type === 'select') {
    const values = stringListValue(value)
    return values.length > 0 ? values.join(', ') : '—'
  }
  if (Array.isArray(value)) {
    if (value.length === 0) {
      return '—'
    }
    return value
      .map((item) => recordFieldString(item))
      .join(', ')
  }
  if (typeof value === 'object') {
    return JSON.stringify(value)
  }
  const text = String(value)
  return text === '' ? '—' : text
}

export function isImageFilename(filename: string): boolean {
  return /\.(png|jpe?g|gif|webp|avif|bmp|svg)$/i.test(filename)
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes <= 0) {
    return '0 B'
  }
  const units = ['B', 'KB', 'MB', 'GB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  const rounded = value >= 10 || unit === 0 ? Math.round(value) : Math.round(value * 10) / 10
  return `${rounded} ${units[unit]}`
}

function pad(number: number): string {
  return String(number)
    .padStart(2, '0')
}

export function toDateTimeInput(iso: unknown): string {
  const text = recordFieldString(iso)
  if (text === '') {
    return ''
  }
  const parsed = new Date(text)
  if (Number.isNaN(parsed.getTime())) {
    return ''
  }
  return `${parsed.getFullYear()}-${pad(parsed.getMonth() + 1)}-${pad(parsed.getDate())}T${pad(
    parsed.getHours(),
  )}:${pad(parsed.getMinutes())}:${pad(parsed.getSeconds())}`
}

export function fromDateTimeInput(value: string): string | null {
  if (value.trim() === '') {
    return null
  }
  const parsed = new Date(value)
  if (Number.isNaN(parsed.getTime())) {
    return null
  }
  return parsed.toISOString()
}
