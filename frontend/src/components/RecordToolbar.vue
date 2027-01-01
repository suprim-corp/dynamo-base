<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { CollectionField } from '../lib/collections'
import type { SortOption } from '../lib/record_query'
import { escapeFilterString } from '../lib/record_values'
import ColumnPicker from './ColumnPicker.vue'

const props = defineProps<{
  search: string
  filterInput: string
  sort: string
  perPage: number
  sortOptions: SortOption[]
  columns: CollectionField[]
  selectedColumns: string[]
}>()

const emit = defineEmits<{
  'update:search': [value: string]
  'update:filterInput': [value: string]
  'update:sort': [value: string]
  'update:perPage': [value: number]
  'update:selectedColumns': [value: string[]]
  apply: []
  clear: []
}>()

const selectedColumnsModel = computed({
  get: () => props.selectedColumns,
  set: (value: string[]) => emit('update:selectedColumns', value),
})
const filterableTypes: Record<string, true> = {
  text: true,
  email: true,
  url: true,
  editor: true,
  number: true,
  bool: true,
  date: true,
  select: true,
  relation: true,
}
const filterFields = computed(() =>
  props.columns.filter((field) => filterableTypes[field.type]),
)
const conditionField = ref('')
const conditionOp = ref('=')
const conditionValue = ref('')
const conditionError = ref('')
const decimalPattern = /^-?(?:\d+\.?\d*|\.\d+)$/
const conditionFieldDef = computed(
  () => props.columns.find((field) => field.name === conditionField.value) ?? null,
)

watch(
  filterFields,
  (fields) => {
    if (!fields.some((field) => field.name === conditionField.value)) {
      conditionField.value = fields[0]?.name ?? ''
    }
  },
  { immediate: true },
)

watch([conditionField, conditionOp, conditionValue], () => {
  conditionError.value = ''
})

function filterLiteral(field: CollectionField | null, raw: string): string | null {
  const value = raw.trim()
  if (field?.type === 'bool') {
    return value === 'true' || value === 'false' ? value : null
  }
  if (field?.type === 'number') {
    if (!decimalPattern.test(value)) {
      return null
    }
    const number = Number(value)
    if (!Number.isFinite(number)) {
      return null
    }
    const literal = String(number)
    return /e/i.test(literal) ? null : literal
  }
  return `"${escapeFilterString(value)}"`
}

function addCondition(): void {
  const field = conditionFieldDef.value
  if (!field) {
    conditionError.value = 'Choose a field.'
    return
  }
  if (conditionValue.value.trim() === '') {
    conditionError.value = field.type === 'bool' ? 'Choose true or false.' : 'Enter a value.'
    return
  }
  const literal = filterLiteral(field, conditionValue.value)
  if (literal === null) {
    conditionError.value =
      field.type === 'bool'
        ? 'Choose true or false.'
        : 'Enter a decimal number without exponent notation.'
    return
  }
  const condition = `${field.name} ${conditionOp.value} ${literal}`
  const current = props.filterInput.trim()
  const next = current === '' ? condition : `(${current}) && ${condition}`
  emit('update:filterInput', next)
  conditionValue.value = ''
  conditionError.value = ''
}

function perPageValue(event: Event): number {
  return Number((event.target as HTMLSelectElement).value)
}
</script>

<template>
  <form class="record-toolbar" @submit.prevent="emit('apply')">
    <label class="filter-field" for="record-search">
      Search
      <input
        id="record-search"
        :value="search"
        type="search"
        placeholder="Text fields and ID"
        autocomplete="off"
        @input="emit('update:search', ($event.target as HTMLInputElement).value)"
      />
    </label>
    <label class="filter-field wide" for="record-filter">
      Filter expression
      <input
        id="record-filter"
        :value="filterInput"
        type="text"
        placeholder='status = "published" && views > 10'
        autocomplete="off"
        spellcheck="false"
        @input="emit('update:filterInput', ($event.target as HTMLInputElement).value)"
      />
    </label>
    <label class="filter-field" for="record-sort">
      Sort
      <select
        id="record-sort"
        :value="sort"
        @change="emit('update:sort', ($event.target as HTMLSelectElement).value)"
      >
        <option v-for="option in sortOptions" :key="option.value" :value="option.value">
          {{ option.label }}
        </option>
      </select>
    </label>
    <label class="filter-field compact" for="record-per-page">
      Per page
      <select
        id="record-per-page"
        :value="String(perPage)"
        @change="emit('update:perPage', perPageValue($event))"
      >
        <option value="10">10</option>
        <option value="25">25</option>
        <option value="50">50</option>
        <option value="100">100</option>
      </select>
    </label>
    <div class="toolbar-actions">
      <button type="submit" class="btn-secondary">Apply</button>
      <button type="button" class="btn-secondary" @click="emit('clear')">Clear</button>
      <details class="filter-builder">
        <summary class="btn-secondary">Build filter</summary>
        <div class="filter-builder-panel">
          <label class="filter-builder-field" for="filter-builder-field">
            Field
            <select id="filter-builder-field" v-model="conditionField">
              <option v-for="field in filterFields" :key="field.name" :value="field.name">
                {{ field.name }}
              </option>
            </select>
          </label>
          <label class="filter-builder-field" for="filter-builder-op">
            Operator
            <select id="filter-builder-op" v-model="conditionOp">
              <option value="=">=</option>
              <option value="!=">!=</option>
              <option value="~">contains (~)</option>
              <option value="!~">does not contain (!~)</option>
              <option value=">">&gt;</option>
              <option value=">=">&gt;=</option>
              <option value="<">&lt;</option>
              <option value="<=">&lt;=</option>
            </select>
          </label>
          <label class="filter-builder-field" for="filter-builder-value">
            Value
            <select
              v-if="conditionFieldDef?.type === 'bool'"
              id="filter-builder-value"
              v-model="conditionValue"
            >
              <option value="">Choose…</option>
              <option value="true">true</option>
              <option value="false">false</option>
            </select>
            <input
              v-else
              id="filter-builder-value"
              v-model="conditionValue"
              type="text"
              autocomplete="off"
            />
          </label>
          <p v-if="conditionError" class="field-error" role="alert">
            {{ conditionError }}
          </p>
          <div class="filter-builder-actions">
            <button type="button" class="btn-secondary" @click="addCondition">
              Add condition
            </button>
          </div>
          <p class="option-hint">
            Conditions are appended to the filter expression with AND.
          </p>
        </div>
      </details>
      <ColumnPicker v-model="selectedColumnsModel" :fields="columns" />
    </div>
  </form>
  <p class="option-hint toolbar-hint">
    Search matches text-like fields. Filter uses PocketBase syntax and is combined with search
    using AND.
  </p>
</template>
