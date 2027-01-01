import { computed, reactive, ref } from 'vue'
import { ApiError, fieldErrors as apiFieldErrors } from '../lib/api'
import { fetchLogs, type LogEntry, type LogPage } from '../lib/logs'

const PAGE_SIZE = 50
// The server scans a bounded number of days per request, so a page can be empty
// while older entries remain. Follow the cursor a limited number of times.
const MAX_EMPTY_HOPS = 10

export interface LogFilters {
  level: string
  from: string
  to: string
}

function toRFC3339(local: string): string {
  if (local === '') {
    return ''
  }
  const parsed = new Date(local)
  if (Number.isNaN(parsed.getTime())) {
    return ''
  }
  return parsed.toISOString()
}

export function useLogs() {
  const filters = reactive<LogFilters>({ level: '', from: '', to: '' })
  const items = ref<LogEntry[]>([])
  const nextCursor = ref('')
  const cursors = ref<string[]>([''])
  const pageIndex = ref(0)
  const loading = ref(false)
  const error = ref('')
  const fieldErrors = ref<Record<string, string>>({})
  let sequence = 0

  const canPrev = computed(() => pageIndex.value > 0)
  const canNext = computed(() => nextCursor.value !== '')

  async function requestPage(cursor: string): Promise<LogPage> {
    const page = await fetchLogs({
      level: filters.level,
      from: toRFC3339(filters.from),
      to: toRFC3339(filters.to),
      cursor,
      limit: PAGE_SIZE,
    })
    return { ...page, items: page.items ?? [] }
  }

  async function fetchPage(cursor: string): Promise<void> {
    sequence += 1
    const current = sequence
    loading.value = true
    error.value = ''
    fieldErrors.value = {}
    try {
      let at = cursor
      let page = await requestPage(at)
      for (let hop = 0; hop < MAX_EMPTY_HOPS; hop += 1) {
        if (current !== sequence || page.items.length > 0 || !page.nextCursor) {
          break
        }
        at = page.nextCursor
        page = await requestPage(at)
      }
      if (current !== sequence) {
        return
      }
      items.value = page.items
      nextCursor.value = page.nextCursor ?? ''
    } catch (failure) {
      if (current !== sequence) {
        return
      }
      items.value = []
      nextCursor.value = ''
      if (failure instanceof ApiError) {
        error.value = failure.message
        fieldErrors.value = apiFieldErrors(failure)
      } else {
        error.value = 'Logs could not be loaded.'
      }
    } finally {
      if (current === sequence) {
        loading.value = false
      }
    }
  }

  async function apply(): Promise<void> {
    cursors.value = ['']
    pageIndex.value = 0
    await fetchPage('')
  }

  async function next(): Promise<void> {
    if (!canNext.value || loading.value) {
      return
    }
    const cursor = nextCursor.value
    cursors.value = [...cursors.value.slice(0, pageIndex.value + 1), cursor]
    pageIndex.value += 1
    await fetchPage(cursor)
  }

  async function prev(): Promise<void> {
    if (!canPrev.value || loading.value) {
      return
    }
    pageIndex.value -= 1
    await fetchPage(cursors.value[pageIndex.value])
  }

  async function reset(): Promise<void> {
    filters.level = ''
    filters.from = ''
    filters.to = ''
    await apply()
  }

  return {
    filters,
    items,
    loading,
    error,
    fieldErrors,
    pageIndex,
    canPrev,
    canNext,
    apply,
    next,
    prev,
    reset,
  }
}
