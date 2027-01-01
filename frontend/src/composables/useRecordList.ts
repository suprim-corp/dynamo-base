import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { getCollection, type CollectionField } from '../lib/collections'
import { activeRecordFilter, buildSortOptions, recordExpandExpression } from '../lib/record_query'
import { fetchRecordPage } from '../lib/record_pager'
import { defaultColumns, tableColumnFields } from '../lib/record_values'
import { recordErrorMessage } from '../lib/records'
import { createRecordListState } from './record_list_state'
import { useRealtimeRefresh } from './useRealtimeRefresh'

interface LoadOptions {
  reset?: boolean
  silent?: boolean
}

export function useRecordList(collectionParam: () => string) {
  const {
    collection, loadingCollection, collectionError,
    search, filterInput, sort, perPage,
    appliedSearch, appliedFilter, appliedSort, appliedPerPage,
    records, totalItems, totalPages, offsetPage,
    paginationMode, cursorStack, nextCursor, loading,
    refreshing, loadError, selectedColumns,
  } = createRecordListState()
  let collectionSeq = 0
  let requestSeq = 0
  const fields = computed<CollectionField[]>(() => collection.value?.fields ?? [])
  const availableColumns = computed<CollectionField[]>(() =>
    collection.value ? tableColumnFields(collection.value) : [],
  )
  const sortOptions = computed(() => buildSortOptions(fields.value))
  const canPrev = computed(() =>
    paginationMode.value === 'cursor' ? cursorStack.value.length > 0 : offsetPage.value > 1,
  )
  const canNext = computed(() =>
    paginationMode.value === 'cursor'
      ? nextCursor.value !== ''
      : offsetPage.value < totalPages.value,
  )
  const pageLabel = computed(() => {
    if (paginationMode.value === 'cursor') {
      return `Page ${cursorStack.value.length + 1}`
    }
    const suffix = totalPages.value > 0 ? ` of ${totalPages.value}` : ''
    return `Page ${offsetPage.value}${suffix}`
  })
  const refreshPage = (): void => {
    void loadPage({ silent: true })
  }
  const realtime = useRealtimeRefresh(refreshPage)

  function currentCursor(): string {
    const stack = cursorStack.value
    return stack.length > 0 ? stack[stack.length - 1] : ''
  }

  async function loadPage(options: LoadOptions = {}): Promise<void> {
    const active = collection.value
    if (!active) {
      return
    }
    if (options.reset) {
      paginationMode.value = 'cursor'
      cursorStack.value = []
      offsetPage.value = 1
      nextCursor.value = ''
    }
    const seq = ++requestSeq
    if (options.silent) {
      refreshing.value = true
    } else {
      loading.value = true
    }
    loadError.value = ''
    try {
      const result = await fetchRecordPage({
        collectionId: active.id,
        filter:
          activeRecordFilter(fields.value, appliedSearch.value, appliedFilter.value) || undefined,
        sort: appliedSort.value,
        perPage: appliedPerPage.value,
        expand: recordExpandExpression(fields.value) || undefined,
        mode: paginationMode.value,
        cursor: currentCursor(),
        page: offsetPage.value,
      })
      if (seq !== requestSeq) {
        return
      }
      records.value = result.records
      totalItems.value = result.totalItems
      totalPages.value = result.totalPages
      nextCursor.value = result.nextCursor
      if (result.mode !== paginationMode.value) {
        paginationMode.value = 'offset'
        offsetPage.value = 1
      }
    } catch (error) {
      if (seq !== requestSeq) {
        return
      }
      if (!options.silent) {
        records.value = []
      }
      loadError.value = recordErrorMessage(error, 'Failed to load records.')
    } finally {
      if (seq === requestSeq) {
        loading.value = false
        refreshing.value = false
      }
    }
  }

  async function loadCollectionAndReset(): Promise<void> {
    const key = collectionParam()
      .trim()
    const seq = ++collectionSeq
    requestSeq += 1
    realtime.stop()
    collection.value = null
    collectionError.value = ''
    records.value = []
    totalItems.value = 0
    loadError.value = ''
    loadingCollection.value = true
    paginationMode.value = 'cursor'
    cursorStack.value = []
    offsetPage.value = 1
    nextCursor.value = ''
    selectedColumns.value = []
    search.value = ''
    filterInput.value = ''
    sort.value = '-created'
    perPage.value = 25
    appliedSearch.value = ''
    appliedFilter.value = ''
    appliedSort.value = '-created'
    appliedPerPage.value = 25
    if (key === '') {
      collectionError.value = 'Missing collection.'
      loadingCollection.value = false
      return
    }
    try {
      const loaded = await getCollection(key)
      if (seq !== collectionSeq) {
        return
      }
      collection.value = loaded
      selectedColumns.value = defaultColumns(loaded)
      loadingCollection.value = false
      await loadPage({ reset: true })
      if (seq === collectionSeq && collection.value) {
        realtime.start(`${collection.value.id}/*`)
      }
    } catch (error) {
      if (seq !== collectionSeq) {
        return
      }
      collectionError.value = recordErrorMessage(error, 'Failed to load collection.')
      loadingCollection.value = false
    }
  }

  function applyFilters(): void {
    appliedSearch.value = search.value
    appliedFilter.value = filterInput.value
    appliedSort.value = sort.value
    appliedPerPage.value = perPage.value
    void loadPage({ reset: true })
  }

  function clearFilters(): void {
    search.value = ''
    filterInput.value = ''
    applyFilters()
  }

  function nextPage(): void {
    if (!canNext.value || loading.value) {
      return
    }
    if (paginationMode.value === 'cursor') {
      cursorStack.value = [...cursorStack.value, nextCursor.value]
    } else {
      offsetPage.value += 1
    }
    void loadPage()
  }

  function prevPage(): void {
    if (!canPrev.value || loading.value) {
      return
    }
    if (paginationMode.value === 'cursor') {
      cursorStack.value = cursorStack.value.slice(0, -1)
    } else {
      offsetPage.value -= 1
    }
    void loadPage()
  }

  function reload(silent = true): Promise<void> {
    return loadPage({ silent })
  }

  function toggleRealtime(): void {
    if (collection.value) {
      realtime.toggle(`${collection.value.id}/*`)
    }
  }

  watch(
    collectionParam,
    () => {
      void loadCollectionAndReset()
    },
    { immediate: true },
  )

  onBeforeUnmount(() => {
    collectionSeq += 1
    requestSeq += 1
    realtime.stop()
  })

  return {
    collection, fields, loadingCollection, collectionError,
    search, filterInput, sort, perPage, sortOptions,
    availableColumns, selectedColumns, records, totalItems,
    loading, refreshing, loadError, canPrev, canNext, pageLabel,
    liveStatus: realtime.status, realtimePaused: realtime.paused,
    loadCollectionAndReset, applyFilters, clearFilters,
    nextPage, prevPage, reload, toggleRealtime,
  }
}
