<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue'
import { RouterLink, useRoute } from 'vue-router'
import AppShell from '../components/AppShell.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import RecordsTable from '../components/RecordsTable.vue'
import RecordToolbar from '../components/RecordToolbar.vue'
import { useRecordList } from '../composables/useRecordList'
import { fetchAppName } from '../lib/app_brand'
import { realtimeStatusLabel } from '../lib/realtime'
import { deleteRecord, recordErrorMessage, type RecordItem } from '../lib/records'

const route = useRoute()
const collectionKey = computed(() =>
  typeof route.params.collection === 'string' ? route.params.collection : '',
)
const appName = ref('DynamoBase')
const selectedIds = ref<string[]>([])
const pendingDelete = ref<RecordItem[] | null>(null)
const deleting = ref(false)
const actionMessage = ref('')
const actionError = ref('')

const {
  collection, loadingCollection, collectionError,
  search, filterInput, sort, perPage, sortOptions,
  availableColumns, selectedColumns, records, totalItems,
  loading, refreshing, loadError, canPrev, canNext, pageLabel,
  liveStatus, realtimePaused, loadCollectionAndReset,
  applyFilters, clearFilters, nextPage, prevPage, reload, toggleRealtime,
} = useRecordList(() => collectionKey.value)

const liveLabel = computed(() => realtimeStatusLabel(realtimePaused.value, liveStatus.value))
const deleteTitle = computed(() =>
  (pendingDelete.value?.length ?? 0) > 1 ? 'Delete records' : 'Delete record',
)
const deleteMessage = computed(() => {
  const targets = pendingDelete.value
  if (!targets || targets.length === 0) {
    return ''
  }
  if (targets.length === 1) {
    return `Permanently delete record "${targets[0].id}"? This cannot be undone.`
  }
  return `Permanently delete ${targets.length} selected records? This cannot be undone.`
})

watch(records, (list) => {
  selectedIds.value = selectedIds.value.filter((id) => list.some((item) => item.id === id))
})

function toggleSelection(id: string, checked: boolean): void {
  if (checked) {
    if (!selectedIds.value.includes(id)) {
      selectedIds.value = [...selectedIds.value, id]
    }
  } else {
    selectedIds.value = selectedIds.value.filter((value) => value !== id)
  }
}

function toggleAll(checked: boolean): void {
  selectedIds.value = checked ? records.value.map((record) => record.id) : []
}

function openDelete(record: RecordItem): void {
  actionMessage.value = ''
  actionError.value = ''
  pendingDelete.value = [record]
}

function openBulkDelete(): void {
  actionMessage.value = ''
  actionError.value = ''
  pendingDelete.value = records.value.filter((record) => selectedIds.value.includes(record.id))
}

function cancelDelete(): void {
  if (!deleting.value) {
    pendingDelete.value = null
  }
}

async function confirmDelete(): Promise<void> {
  const targets = pendingDelete.value
  const active = collection.value
  if (!targets || targets.length === 0 || !active || deleting.value) {
    return
  }
  deleting.value = true
  actionMessage.value = ''
  actionError.value = ''
  const failedIds: string[] = []
  let firstFailure = ''
  for (const record of targets) {
    try {
      await deleteRecord(active.id, record.id)
    } catch (error) {
      failedIds.push(record.id)
      if (firstFailure === '') {
        firstFailure = recordErrorMessage(error, 'Failed to delete record.')
      }
    }
  }
  deleting.value = false
  pendingDelete.value = null
  const deletedCount = targets.length - failedIds.length
  if (failedIds.length > 0) {
    selectedIds.value = failedIds
    actionError.value = `${failedIds.length} of ${targets.length} record(s) could not be deleted. ${firstFailure}`
  } else {
    selectedIds.value = []
    actionMessage.value = `Deleted ${deletedCount} record(s).`
  }
  await reload(targets.length > 1)
}

onMounted(() => {
  void fetchAppName().then((name) => {
    appName.value = name
  })
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="editor-top">
      <RouterLink :to="{ name: 'collections' }" class="back-link">← Collections</RouterLink>
    </div>

    <p v-if="loadingCollection" class="hint" aria-busy="true">Loading collection…</p>
    <div v-else-if="collectionError" class="alert alert-row" role="alert">
      <span>{{ collectionError }}</span>
      <button type="button" class="btn-link" @click="loadCollectionAndReset">Retry</button>
    </div>

    <template v-else-if="collection">
      <div class="page-head">
        <div>
          <h1 class="page-title">
            {{ collection.name }}
            <span class="badge" :class="{ auth: collection.type === 'auth' }">
              {{ collection.type === 'auth' ? 'Auth' : 'Base' }}
            </span>
          </h1>
          <p class="page-subtitle">Browse, filter and edit records in this collection.</p>
        </div>
        <div class="head-actions">
          <span class="live-state" :data-status="realtimePaused ? 'paused' : liveStatus">
            Live: {{ liveLabel }}
          </span>
          <button type="button" class="btn-secondary" :aria-pressed="realtimePaused" @click="toggleRealtime">
            {{ realtimePaused ? 'Resume live updates' : 'Pause live updates' }}
          </button>
          <RouterLink
            class="btn-secondary"
            :to="{ name: 'collection-edit', params: { collection: collection.id } }"
          >
            Edit collection
          </RouterLink>
          <RouterLink
            class="btn-primary link-button"
            :to="{ name: 'record-new', params: { collection: collectionKey } }"
          >
            New record
          </RouterLink>
        </div>
      </div>

      <p v-if="actionMessage" class="alert success" role="status">{{ actionMessage }}</p>
      <div v-if="actionError" class="alert alert-row" role="alert">
        <span>{{ actionError }}</span>
        <button type="button" class="btn-link" @click="actionError = ''">Dismiss</button>
      </div>
      <div v-if="loadError" class="alert alert-row" role="alert">
        <span>{{ loadError }}</span>
        <button type="button" class="btn-link" @click="reload(false)">Retry</button>
      </div>

      <RecordToolbar
        v-model:search="search"
        v-model:filter-input="filterInput"
        v-model:sort="sort"
        v-model:per-page="perPage"
        v-model:selected-columns="selectedColumns"
        :sort-options="sortOptions"
        :columns="availableColumns"
        @apply="applyFilters"
        @clear="clearFilters"
      />

      <div class="record-summary">
        <span v-if="!loading">{{ totalItems }} record(s)</span>
        <span v-if="refreshing" class="option-hint" aria-live="polite">Refreshing live data…</span>
        <button
          v-if="selectedIds.length > 0"
          type="button"
          class="btn-row danger"
          @click="openBulkDelete"
        >
          Delete selected ({{ selectedIds.length }})
        </button>
      </div>

      <p v-if="loading" class="hint" aria-busy="true">Loading records…</p>
      <p v-else-if="!loadError && records.length === 0 && !canPrev" class="empty-state">
        No records found. Create one or adjust the filters.
      </p>
      <template v-else-if="records.length > 0 || canPrev">
        <RecordsTable
          v-if="records.length > 0"
          :records="records"
          :fields="availableColumns"
          :selected-columns="selectedColumns"
          :selected-ids="selectedIds"
          :collection-key="collectionKey"
          @toggle-selection="toggleSelection"
          @toggle-all="toggleAll"
          @remove="openDelete"
        />
        <p v-else class="empty-state">This page is empty. Use Previous to return to earlier records.</p>
        <nav class="record-pagination" aria-label="Record pagination">
          <button type="button" class="btn-secondary" :disabled="!canPrev || loading" @click="prevPage">
            Previous
          </button>
          <span class="pagination-label">{{ pageLabel }}</span>
          <button type="button" class="btn-secondary" :disabled="!canNext || loading" @click="nextPage">
            Next
          </button>
        </nav>
      </template>

      <ConfirmDialog
        :open="pendingDelete !== null"
        :title="deleteTitle"
        :message="deleteMessage"
        :confirm-label="deleteTitle"
        :busy="deleting"
        @confirm="confirmDelete"
        @cancel="cancelDelete"
      />
    </template>
  </AppShell>
</template>
