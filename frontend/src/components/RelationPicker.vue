<script setup lang="ts">
import { computed, reactive, ref, useId, watch } from 'vue'
import type { CollectionField, CollectionRecord } from '../lib/collections'
import { getCollection } from '../lib/collections'
import { recordLabel } from '../lib/record_format'
import { buildSearchFilter, fieldMaxSelect, searchableFieldNames } from '../lib/record_values'
import { getRecord, listRecords, recordErrorMessage, type RecordItem } from '../lib/records'

const props = defineProps<{
  field: CollectionField
  modelValue: string | string[]
  expanded?: unknown
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string | string[]]
}>()

const inputId = useId()
const targetId = computed(() =>
  typeof props.field.collectionId === 'string' ? props.field.collectionId : '',
)
const multi = computed(() => fieldMaxSelect(props.field) > 1)
const maxSelect = computed(() => fieldMaxSelect(props.field))
const search = ref('')
const results = ref<RecordItem[]>([])
const loading = ref(false)
const searched = ref(false)
const error = ref('')
const target = ref<CollectionRecord | null>(null)
const cache = reactive(new Map<string, RecordItem | null>())
const attempted = new Set<string>()
let sequence = 0

const selectedIds = computed<string[]>(() => {
  if (Array.isArray(props.modelValue)) {
    return props.modelValue.filter((value) => value !== '')
  }
  return props.modelValue ? [props.modelValue] : []
})

const atLimit = computed(() => multi.value && selectedIds.value.length >= maxSelect.value)
const visibleResults = computed(() =>
  results.value.filter(
    (record) => !multi.value || !selectedIds.value.includes(record.id),
  ),
)

function labelFor(id: string): string {
  const record = cache.get(id)
  return record ? recordLabel(record, props.field.displayFields) : id
}

function seedExpanded(): void {
  const expanded = props.expanded
  const list = Array.isArray(expanded) ? expanded : expanded ? [expanded] : []
  for (const item of list) {
    if (item && typeof item === 'object') {
      const record = item as RecordItem
      if (typeof record.id === 'string' && record.id !== '') {
        cache.set(record.id, record)
      }
    }
  }
}

function ensureSelectedLoaded(): void {
  if (targetId.value === '') {
    return
  }
  for (const id of selectedIds.value) {
    if (cache.has(id) || attempted.has(id)) {
      continue
    }
    attempted.add(id)
    getRecord(targetId.value, id)
      .then((record) => {
        cache.set(id, record)
      })
      .catch(() => {
        cache.set(id, null)
      })
  }
}

async function runSearch(term: string): Promise<void> {
  if (targetId.value === '') {
    error.value = 'This relation has no target collection.'
    return
  }
  const current = ++sequence
  loading.value = true
  error.value = ''
  try {
    let collection = target.value
    if (!collection) {
      collection = await getCollection(targetId.value)
      if (current !== sequence) {
        return
      }
      target.value = collection
    }
    const fields = searchableFieldNames(collection.fields ?? [])
    const filter = buildSearchFilter(term, fields)
    const response = await listRecords(targetId.value, {
      filter: filter || undefined,
      sort: '-created',
      perPage: 20,
      skipTotal: true,
    })
    if (current !== sequence) {
      return
    }
    results.value = response.items
    for (const record of response.items) {
      cache.set(record.id, record)
    }
    searched.value = true
  } catch (caught) {
    if (current !== sequence) {
      return
    }
    results.value = []
    searched.value = true
    error.value = recordErrorMessage(caught, 'Failed to search related records.')
  } finally {
    if (current === sequence) {
      loading.value = false
    }
  }
}

function onFocus(): void {
  if (results.value.length === 0 && !loading.value) {
    void runSearch(search.value)
  }
}

function onInput(): void {
  void runSearch(search.value)
}

function selectRecord(record: RecordItem): void {
  cache.set(record.id, record)
  if (multi.value) {
    if (selectedIds.value.includes(record.id) || atLimit.value) {
      return
    }
    emit('update:modelValue', [...selectedIds.value, record.id])
    search.value = ''
    results.value = []
    return
  }
  emit('update:modelValue', record.id)
  search.value = ''
  results.value = []
}

function removeRecord(id: string): void {
  if (multi.value) {
    emit(
      'update:modelValue',
      selectedIds.value.filter((value) => value !== id),
    )
    return
  }
  emit('update:modelValue', '')
}

watch(
  () => props.expanded,
  () => {
    seedExpanded()
    ensureSelectedLoaded()
  },
  { immediate: true },
)

watch(selectedIds, () => {
  ensureSelectedLoaded()
})
</script>

<template>
  <div class="relation-picker">
    <div v-if="selectedIds.length > 0" class="relation-chips">
      <span v-for="id in selectedIds" :key="id" class="relation-chip">
        <span class="relation-chip-label">{{ labelFor(id) }}</span>
        <span v-if="labelFor(id) !== id" class="relation-chip-id">{{ id }}</span>
        <button
          type="button"
          class="relation-chip-remove"
          :aria-label="`Remove ${labelFor(id)}`"
          @click="removeRecord(id)"
        >
          ×
        </button>
      </span>
    </div>

    <input
      :id="inputId"
      v-model="search"
      type="search"
      class="relation-search"
      :placeholder="`Search ${target?.name ?? 'records'} by name or ID`"
      :disabled="targetId === '' || atLimit"
      autocomplete="off"
      :aria-label="`Search related records for ${field.name}`"
      @focus="onFocus"
      @input="onInput"
    />

    <p v-if="atLimit" class="option-hint">
      Maximum of {{ maxSelect }} related records selected.
    </p>
    <p v-if="loading" class="option-hint" aria-busy="true">Searching…</p>
    <p v-if="error" class="field-error" role="alert">{{ error }}</p>

    <ul v-if="visibleResults.length > 0" class="relation-results">
      <li v-for="record in visibleResults" :key="record.id">
        <button type="button" class="relation-result" @click="selectRecord(record)">
          <span class="relation-result-label">
            {{ recordLabel(record, field.displayFields) }}
          </span>
          <span class="relation-result-id">{{ record.id }}</span>
        </button>
      </li>
    </ul>
    <p v-else-if="searched && !loading && !error" class="option-hint">
      No matching records.
    </p>
  </div>
</template>
