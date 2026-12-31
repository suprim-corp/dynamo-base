import { listText, parseListText } from './collection_field_types'

type FieldRecord = Record<string, unknown>

export function fieldText(field: FieldRecord, key: string): string {
  const value = field[key]
  if (typeof value === 'string') {
    return value
  }
  return ''
}

export function fieldNumber(field: FieldRecord, key: string, fallback = 0): number {
  const value = field[key]
  if (typeof value === 'number' && Number.isFinite(value)) {
    return value
  }
  return fallback
}

export function fieldBool(field: FieldRecord, key: string): boolean {
  return Boolean(field[key])
}

export function fieldList(field: FieldRecord, key: string): string {
  return listText(field[key])
}

export function setFieldText(field: FieldRecord, key: string, event: Event): void {
  const target = event.target as HTMLInputElement | HTMLTextAreaElement | HTMLSelectElement
  field[key] = target.value
}

export function setFieldNumber(field: FieldRecord, key: string, event: Event): void {
  const target = event.target as HTMLInputElement
  if (target.value === '') {
    field[key] = ''
    return
  }
  const parsed = Number(target.value)
  field[key] = Number.isFinite(parsed) ? parsed : ''
}

export function setFieldBool(field: FieldRecord, key: string, event: Event): void {
  const target = event.target as HTMLInputElement
  field[key] = target.checked
}

export function setFieldList(field: FieldRecord, key: string, event: Event): void {
  const target = event.target as HTMLTextAreaElement
  field[key] = parseListText(target.value)
}
