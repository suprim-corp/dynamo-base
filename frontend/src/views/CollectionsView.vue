<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import { RouterLink, useRouter } from 'vue-router'
import AppShell from '../components/AppShell.vue'
import CollectionsTable from '../components/CollectionsTable.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { fetchAppName } from '../lib/app_brand'
import {
  collectionErrorMessage,
  deleteCollection,
  listCollections,
  truncateCollection,
  type CollectionRecord,
} from '../lib/collections'

type DialogKind = 'delete' | 'truncate'

interface PendingAction {
  kind: DialogKind
  collection: CollectionRecord
}

const router = useRouter()
const appName = ref('DynamoBase')
const collections = ref<CollectionRecord[]>([])
const loading = ref(true)
const loadError = ref('')
const query = ref('')
const typeFilter = ref<'all' | 'base' | 'auth'>('all')
const actionMessage = ref('')
const actionError = ref('')
const pending = ref<PendingAction | null>(null)
const dialogBusy = ref(false)

const filteredCollections = computed(() => {
  const needle = query.value.trim().toLowerCase()
  return collections.value.filter((collection) => {
    if (typeFilter.value !== 'all' && collection.type !== typeFilter.value) {
      return false
    }
    if (needle === '') {
      return true
    }
    const name = String(collection.name ?? '').toLowerCase()
    const id = String(collection.id ?? '').toLowerCase()
    const type = String(collection.type ?? '').toLowerCase()
    return name.includes(needle) || id.includes(needle) || type.includes(needle)
  })
})

const dialogTitle = computed(() => {
  if (!pending.value) {
    return ''
  }
  return pending.value.kind === 'delete' ? 'Delete collection' : 'Truncate collection'
})

const dialogMessage = computed(() => {
  if (!pending.value) {
    return ''
  }
  const name = pending.value.collection.name
  if (pending.value.kind === 'delete') {
    return `Permanently delete the collection "${name}" and all of its records? This cannot be undone.`
  }
  return `Permanently delete all records in "${name}"? The collection schema remains intact. This cannot be undone.`
})

const dialogConfirmLabel = computed(() => {
  if (!pending.value) {
    return 'Confirm'
  }
  return pending.value.kind === 'delete' ? 'Delete collection' : 'Truncate collection'
})

async function load(): Promise<void> {
  loading.value = true
  loadError.value = ''
  try {
    const [list, name] = await Promise.all([listCollections(), fetchAppName()])
    collections.value = list
    appName.value = name
  } catch (error) {
    loadError.value = collectionErrorMessage(error, 'Failed to load collections.')
  } finally {
    loading.value = false
  }
}

function openDialog(kind: DialogKind, collection: CollectionRecord): void {
  actionError.value = ''
  actionMessage.value = ''
  pending.value = { kind, collection }
}

function closeDialog(): void {
  if (!dialogBusy.value) {
    pending.value = null
  }
}

function duplicateCollection(collection: CollectionRecord): void {
  void router.push({ name: 'collection-new', query: { duplicate: collection.id } })
}

async function confirmAction(): Promise<void> {
  const action = pending.value
  if (!action || dialogBusy.value) {
    return
  }
  dialogBusy.value = true
  actionError.value = ''
  actionMessage.value = ''
  try {
    if (action.kind === 'delete') {
      await deleteCollection(action.collection.id)
      actionMessage.value = `Deleted collection "${action.collection.name}".`
    } else {
      await truncateCollection(action.collection.id)
      actionMessage.value = `Removed all records from "${action.collection.name}".`
    }
    pending.value = null
    await load()
  } catch (error) {
    pending.value = null
    actionError.value = collectionErrorMessage(
      error,
      action.kind === 'delete' ? 'Failed to delete collection.' : 'Failed to truncate collection.',
    )
  } finally {
    dialogBusy.value = false
  }
}

onMounted(() => {
  void load()
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="page-head">
      <div>
        <h1 class="page-title">Collections</h1>
        <p class="page-subtitle">Define schemas, API rules and indexes for your records.</p>
      </div>
      <div class="head-actions">
        <RouterLink class="btn-primary link-button" :to="{ name: 'collection-new' }">
          New collection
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
      <button type="button" class="btn-link" @click="load">Retry</button>
    </div>

    <div class="filter-bar">
      <label class="filter-field" for="collection-search">
        Search collections
        <input
          id="collection-search"
          v-model="query"
          type="search"
          placeholder="Name, ID or type"
          autocomplete="off"
        />
      </label>
      <label class="filter-field" for="collection-type">
        Collection type
        <select id="collection-type" v-model="typeFilter">
          <option value="all">All types</option>
          <option value="base">Base</option>
          <option value="auth">Auth</option>
        </select>
      </label>
    </div>

    <p v-if="loading" class="hint" aria-busy="true">Loading collections…</p>

    <div v-else-if="collections.length === 0 && !loadError" class="empty-state">
      No collections yet. Create one to get started.
    </div>

    <div v-else-if="filteredCollections.length === 0" class="empty-state">
      No collections match the current filters.
    </div>

    <CollectionsTable
      v-else
      :collections="filteredCollections"
      @duplicate="duplicateCollection"
      @truncate="openDialog('truncate', $event)"
      @remove="openDialog('delete', $event)"
    />

    <ConfirmDialog
      :open="pending !== null"
      :title="dialogTitle"
      :message="dialogMessage"
      :confirm-label="dialogConfirmLabel"
      :busy="dialogBusy"
      @confirm="confirmAction"
      @cancel="closeDialog"
    />
  </AppShell>
</template>
