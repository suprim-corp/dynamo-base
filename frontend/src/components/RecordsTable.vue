<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink } from 'vue-router'
import type { CollectionField } from '../lib/collections'
import { formatRecordValue } from '../lib/record_format'
import type { RecordItem } from '../lib/records'

const props = defineProps<{
  records: RecordItem[]
  fields: CollectionField[]
  selectedColumns: string[]
  selectedIds: string[]
  collectionKey: string
}>()

const emit = defineEmits<{
  toggleSelection: [id: string, checked: boolean]
  toggleAll: [checked: boolean]
  remove: [record: RecordItem]
}>()

interface TableColumn {
  name: string
  label: string
  field: CollectionField
}

const columnMap = computed(() => {
  const map = new Map<string, CollectionField>()
  for (const field of props.fields) {
    map.set(field.name, field)
  }
  return map
})

const columns = computed<TableColumn[]>(() => {
  const out: TableColumn[] = []
  for (const name of props.selectedColumns) {
    const field = columnMap.value.get(name)
    if (!field) {
      continue
    }
    out.push({
      name,
      label: name === 'id' ? 'ID' : name,
      field,
    })
  }
  return out
})

const allSelected = computed(
  () =>
    props.records.length > 0 &&
    props.records.every((record) => props.selectedIds.includes(record.id)),
)
const someSelected = computed(() =>
  props.records.some((record) => props.selectedIds.includes(record.id)),
)

function cellValue(record: RecordItem, field: CollectionField): string {
  return formatRecordValue(record, field)
}
</script>

<template>
  <div class="table-wrap">
    <table class="data-table records-table">
      <caption class="sr-only">Records</caption>
      <thead>
        <tr>
          <th scope="col" class="selection-cell">
            <label class="sr-only" for="select-all-records">Select all records on this page</label>
            <input
              id="select-all-records"
              type="checkbox"
              :checked="allSelected"
              :indeterminate="someSelected && !allSelected"
              @change="emit('toggleAll', ($event.target as HTMLInputElement).checked)"
            />
          </th>
          <th v-for="column in columns" :key="column.name" scope="col">
            {{ column.label }}
          </th>
          <th scope="col">Actions</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="record in records" :key="record.id">
          <td class="selection-cell">
            <label class="sr-only" :for="`select-record-${record.id}`">
              Select record {{ record.id }}
            </label>
            <input
              :id="`select-record-${record.id}`"
              type="checkbox"
              :checked="selectedIds.includes(record.id)"
              @change="
                emit('toggleSelection', record.id, ($event.target as HTMLInputElement).checked)
              "
            />
          </td>
          <td v-for="column in columns" :key="column.name" :title="cellValue(record, column.field)">
            <span class="cell-clip">{{ cellValue(record, column.field) }}</span>
          </td>
          <td>
            <div class="table-actions">
              <RouterLink
                class="btn-row"
                :to="{
                  name: 'record-edit',
                  params: { collection: collectionKey, id: record.id },
                }"
              >
                Edit
              </RouterLink>
              <button
                type="button"
                class="btn-row danger"
                :aria-label="`Delete record ${record.id}`"
                @click="emit('remove', record)"
              >
                Delete
              </button>
            </div>
          </td>
        </tr>
      </tbody>
    </table>
  </div>
</template>
