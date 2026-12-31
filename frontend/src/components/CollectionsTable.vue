<script setup lang="ts">
import { RouterLink } from 'vue-router'
import type { CollectionRecord } from '../lib/collections'

defineProps<{
  collections: CollectionRecord[]
}>()

const emit = defineEmits<{
  duplicate: [collection: CollectionRecord]
  truncate: [collection: CollectionRecord]
  remove: [collection: CollectionRecord]
}>()

function fieldCount(collection: CollectionRecord): number {
  if (!Array.isArray(collection.fields)) {
    return 0
  }
  return collection.fields.length
}
</script>

<template>
  <div class="table-wrap">
    <table class="data-table">
      <caption class="sr-only">
        Collections
      </caption>
      <thead>
        <tr>
          <th scope="col">Name</th>
          <th scope="col">Type</th>
          <th scope="col">ID</th>
          <th scope="col">Fields</th>
          <th scope="col">Actions</th>
        </tr>
      </thead>
      <tbody>
        <tr v-for="collection in collections" :key="collection.id">
          <td>
            <div class="cell-name">
              <RouterLink
                :to="{ name: 'collection-edit', params: { collection: collection.id } }"
              >
                {{ collection.name }}
              </RouterLink>
              <span v-if="collection.system" class="badge">System</span>
            </div>
          </td>
          <td>
            <span class="badge" :class="{ auth: collection.type === 'auth' }">
              {{ collection.type === 'auth' ? 'Auth' : 'Base' }}
            </span>
          </td>
          <td class="cell-code">{{ collection.id }}</td>
          <td>{{ fieldCount(collection) }}</td>
          <td>
            <div class="table-actions">
              <RouterLink
                class="btn-row"
                :to="{ name: 'records', params: { collection: collection.id } }"
              >
                Records
              </RouterLink>
              <RouterLink
                class="btn-row"
                :to="{ name: 'collection-edit', params: { collection: collection.id } }"
              >
                Edit
              </RouterLink>
              <button type="button" class="btn-row" @click="emit('duplicate', collection)">
                Duplicate
              </button>
              <button
                type="button"
                class="btn-row"
                :disabled="Boolean(collection.system)"
                :title="
                  collection.system
                    ? 'System collections cannot be truncated from the admin UI.'
                    : undefined
                "
                @click="emit('truncate', collection)"
              >
                Truncate
              </button>
              <button
                type="button"
                class="btn-row danger"
                :disabled="Boolean(collection.system)"
                :title="collection.system ? 'System collections cannot be deleted.' : undefined"
                @click="emit('remove', collection)"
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
