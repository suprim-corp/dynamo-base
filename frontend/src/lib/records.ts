import { ApiError, apiRequest, fieldErrors } from './api'

export interface RecordItem {
  id: string
  collectionId?: string
  collectionName?: string
  created?: string
  updated?: string
  expand?: Record<string, unknown>
  [key: string]: unknown
}

export interface RecordListResponse {
  page: number
  perPage: number
  totalItems: number
  totalPages: number
  items: RecordItem[]
  nextCursor?: string
}

export interface RecordListQuery {
  filter?: string
  sort?: string
  expand?: string
  fields?: string
  page?: number
  perPage?: number
  skipTotal?: boolean
  cursor?: string
}

export interface RecordSubmission {
  body?: Record<string, unknown>
  formData?: FormData
}

interface RecordGetQuery {
  expand?: string
  fields?: string
}

interface FileURLOptions {
  token?: string
  download?: boolean
}

function recordCollectionPath(collection: string): string {
  return `/collections/${encodeURIComponent(collection)}/records`
}

function recordPath(collection: string, id: string): string {
  return `${recordCollectionPath(collection)}/${encodeURIComponent(id)}`
}

function queryOf(query: RecordListQuery): Record<string, string | number | boolean | undefined> {
  return {
    filter: query.filter || undefined,
    sort: query.sort,
    expand: query.expand || undefined,
    fields: query.fields || undefined,
    page: query.page,
    perPage: query.perPage,
    skipTotal: query.skipTotal,
    cursor: query.cursor,
  }
}

export function listRecords(
  collection: string,
  query: RecordListQuery = {},
): Promise<RecordListResponse> {
  return apiRequest<RecordListResponse>(recordCollectionPath(collection), {
    query: queryOf(query),
  })
}

export function getRecord(
  collection: string,
  id: string,
  query: RecordGetQuery = {},
): Promise<RecordItem> {
  return apiRequest<RecordItem>(recordPath(collection, id), {
    query: { expand: query.expand || undefined, fields: query.fields || undefined },
  })
}

export function createRecord(
  collection: string,
  submission: RecordSubmission,
  expand?: string,
): Promise<RecordItem> {
  return apiRequest<RecordItem>(recordCollectionPath(collection), {
    method: 'POST',
    body: submission.formData ?? submission.body ?? {},
    query: { expand: expand || undefined },
  })
}

export function updateRecord(
  collection: string,
  id: string,
  submission: RecordSubmission,
  expand?: string,
): Promise<RecordItem> {
  return apiRequest<RecordItem>(recordPath(collection, id), {
    method: 'PATCH',
    body: submission.formData ?? submission.body ?? {},
    query: { expand: expand || undefined },
  })
}

export async function deleteRecord(collection: string, id: string): Promise<void> {
  await apiRequest<null>(recordPath(collection, id), { method: 'DELETE' })
}

export async function requestFileToken(): Promise<string> {
  const result = await apiRequest<{ token?: string }>('/files/token', { method: 'POST' })
  if (typeof result.token !== 'string' || result.token === '') {
    throw new ApiError(0, 'The server did not return a file token.')
  }
  return result.token
}

export function fileURL(
  collectionId: string,
  recordId: string,
  filename: string,
  options: FileURLOptions = {},
): string {
  const path = `/api/files/${encodeURIComponent(collectionId)}/${encodeURIComponent(
    recordId,
  )}/${encodeURIComponent(filename)}`
  const params = new URLSearchParams()
  if (options.token) {
    params.set('token', options.token)
  }
  if (options.download) {
    params.set('download', '1')
  }
  const query = params.toString()
  return query ? `${path}?${query}` : path
}

export function recordErrorMessage(error: unknown, fallback: string): string {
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
