import { ApiError, fieldErrors } from './api'
import { listRecords, type RecordItem, type RecordListResponse } from './records'

export type RecordPaginationMode = 'cursor' | 'offset'

export interface RecordPageRequest {
  collectionId: string
  filter?: string
  sort: string
  perPage: number
  expand?: string
  mode: RecordPaginationMode
  cursor: string
  page: number
}

export interface RecordPageResult {
  records: RecordItem[]
  totalItems: number
  totalPages: number
  nextCursor: string
  mode: RecordPaginationMode
}

async function fetchOffset(request: RecordPageRequest, page: number): Promise<RecordPageResult> {
  const response: RecordListResponse = await listRecords(request.collectionId, {
    filter: request.filter,
    sort: request.sort,
    perPage: request.perPage,
    expand: request.expand,
    page,
  })
  return {
    records: response.items,
    totalItems: response.totalItems,
    totalPages: response.totalPages,
    nextCursor: '',
    mode: 'offset',
  }
}

export async function fetchRecordPage(request: RecordPageRequest): Promise<RecordPageResult> {
  if (request.mode === 'offset') {
    return fetchOffset(request, request.page)
  }
  const base = {
    filter: request.filter,
    sort: request.sort,
    perPage: request.perPage,
    expand: request.expand,
  }
  try {
    const [response, count] = await Promise.all([
      listRecords(request.collectionId, { ...base, cursor: request.cursor }),
      listRecords(request.collectionId, { ...base, perPage: 1, page: 1, fields: 'id' }),
    ])
    return {
      records: response.items,
      totalItems: count.totalItems,
      totalPages: 0,
      nextCursor: response.nextCursor ?? '',
      mode: 'cursor',
    }
  } catch (error) {
    if (error instanceof ApiError && fieldErrors(error).cursor) {
      return fetchOffset(request, 1)
    }
    throw error
  }
}
