import { ApiError, apiRequest, fieldErrors } from './api'

export type CollectionType = 'base' | 'auth'
export type RuleKey = 'listRule' | 'viewRule' | 'createRule' | 'updateRule' | 'deleteRule'

export const RULE_KEYS: RuleKey[] = [
  'listRule',
  'viewRule',
  'createRule',
  'updateRule',
  'deleteRule',
]

export interface CollectionField {
  [key: string]: unknown
  name: string
  type: string
  id?: string
  system?: boolean
  hidden?: boolean
  required?: boolean
  indexed?: boolean
}

export interface CollectionRecord {
  [key: string]: unknown
  id: string
  name: string
  type: string
  system?: boolean
  fields?: CollectionField[]
  listRule?: string | null
  viewRule?: string | null
  createRule?: string | null
  updateRule?: string | null
  deleteRule?: string | null
}

interface CollectionListResponse {
  page: number
  perPage: number
  totalItems: number
  totalPages: number
  items: CollectionRecord[]
}

function collectionPath(idOrName: string): string {
  return `/collections/${encodeURIComponent(idOrName)}`
}

export async function listCollections(): Promise<CollectionRecord[]> {
  const result = await apiRequest<CollectionListResponse>('/collections', {
    query: { perPage: 1000, sort: 'name' },
  })
  return result.items ?? []
}

export function getCollection(idOrName: string): Promise<CollectionRecord> {
  return apiRequest<CollectionRecord>(collectionPath(idOrName))
}

export function createCollection(payload: Record<string, unknown>): Promise<CollectionRecord> {
  return apiRequest<CollectionRecord>('/collections', {
    method: 'POST',
    body: payload,
  })
}

export function updateCollection(
  idOrName: string,
  payload: Record<string, unknown>,
): Promise<CollectionRecord> {
  return apiRequest<CollectionRecord>(collectionPath(idOrName), {
    method: 'PATCH',
    body: payload,
  })
}

export async function deleteCollection(idOrName: string): Promise<void> {
  await apiRequest<null>(collectionPath(idOrName), { method: 'DELETE' })
}

export async function truncateCollection(idOrName: string): Promise<void> {
  await apiRequest<null>(`${collectionPath(idOrName)}/truncate`, { method: 'DELETE' })
}

export function collectionErrorMessage(error: unknown, fallback: string): string {
  if (error instanceof ApiError) {
    const details = Object.values(fieldErrors(error))
    if (details.length > 0) {
      return details.join(' ')
    }
    return error.message
  }
  if (error instanceof Error && error.message) {
    return error.message
  }
  return fallback
}
