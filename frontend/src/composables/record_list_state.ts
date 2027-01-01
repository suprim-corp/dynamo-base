import { ref } from 'vue'
import type { CollectionRecord } from '../lib/collections'
import type { RecordItem } from '../lib/records'

export function createRecordListState() {
  return {
    collection: ref<CollectionRecord | null>(null),
    loadingCollection: ref(true),
    collectionError: ref(''),
    search: ref(''),
    filterInput: ref(''),
    sort: ref('-created'),
    perPage: ref(25),
    appliedSearch: ref(''),
    appliedFilter: ref(''),
    appliedSort: ref('-created'),
    appliedPerPage: ref(25),
    records: ref<RecordItem[]>([]),
    totalItems: ref(0),
    totalPages: ref(0),
    offsetPage: ref(1),
    paginationMode: ref<'cursor' | 'offset'>('cursor'),
    cursorStack: ref<string[]>([]),
    nextCursor: ref(''),
    loading: ref(false),
    refreshing: ref(false),
    loadError: ref(''),
    selectedColumns: ref<string[]>([]),
  }
}
