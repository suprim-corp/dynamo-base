import type { CollectionField } from './collections'
import {
  buildSearchFilter,
  combineFilters,
  relationExpandFields,
  searchableFieldNames,
} from './record_values'

export interface SortOption {
  value: string
  label: string
}

export function buildSortOptions(fields: CollectionField[]): SortOption[] {
  const options: SortOption[] = [
    { value: '-created', label: 'Created (newest first)' },
    { value: 'created', label: 'Created (oldest first)' },
    { value: '-updated', label: 'Updated (newest first)' },
    { value: 'updated', label: 'Updated (oldest first)' },
  ]
  for (const field of fields) {
    if (field.name === 'id' || field.name === 'tokenKey' || field.type === 'password') {
      continue
    }
    options.push({ value: field.name, label: `${field.name} ascending` })
    options.push({ value: `-${field.name}`, label: `${field.name} descending` })
  }
  return options
}

export function activeRecordFilter(
  fields: CollectionField[],
  search: string,
  filter: string,
): string {
  const names = searchableFieldNames(fields)
  const searchExpr = buildSearchFilter(search, names)
  return combineFilters(searchExpr, filter)
}

export function recordExpandExpression(fields: CollectionField[]): string {
  return relationExpandFields(fields)
    .join(',')
}
