<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AppShell from '../components/AppShell.vue'
import { ApiError } from '../lib/api'
import { fetchAppName } from '../lib/app_brand'
import { fetchBackups, type BackupStatus } from '../lib/backups'
import { formatBackupSize, formatBackupTime } from '../lib/backup_format'

const appName = ref('DynamoBase')
const status = ref<BackupStatus | null>(null)
const loading = ref(true)
const error = ref('')

const backups = computed(() => status.value?.backups ?? [])

async function load(): Promise<void> {
  loading.value = true
  error.value = ''
  try {
    status.value = await fetchBackups()
  } catch (failure) {
    status.value = null
    error.value = failure instanceof ApiError ? failure.message : 'Backups could not be loaded.'
  } finally {
    loading.value = false
  }
}

onMounted(() => {
  void fetchAppName().then((name) => {
    appName.value = name
  })
  void load()
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="page-head">
      <div>
        <h1 class="page-title">Backups</h1>
        <p class="page-subtitle">
          DynamoDB point-in-time recovery and on-demand backup metadata for this table.
        </p>
      </div>
      <button type="button" class="btn-secondary" :disabled="loading" @click="load">
        {{ loading ? 'Refreshing…' : 'Refresh' }}
      </button>
    </div>

    <div v-if="error" class="alert alert-row" role="alert">
      <span>{{ error }}</span>
      <button type="button" class="btn-link" @click="load">Retry</button>
    </div>

    <p v-if="loading && !status" class="hint" aria-busy="true">Loading backups…</p>

    <template v-if="status">
      <p v-if="!status.supported" class="alert" role="status">
        {{ status.message || 'Backups are not supported by this DynamoDB endpoint.' }}
      </p>

      <section class="cards" aria-label="Point-in-time recovery">
        <article class="card">
          <p class="card-label">Table</p>
          <p class="card-value small">{{ status.table }}</p>
        </article>
        <article class="card">
          <p class="card-label">Point-in-time recovery</p>
          <p class="card-value small">
            {{ status.pitrEnabled ? 'Enabled' : 'Disabled' }}
          </p>
          <p class="card-detail">{{ status.pitrStatus || 'Status not reported' }}</p>
        </article>
        <article class="card">
          <p class="card-label">Restorable window</p>
          <p class="card-detail">
            From {{ formatBackupTime(status.earliestRestorableTime) }}
          </p>
          <p class="card-detail">
            To {{ formatBackupTime(status.latestRestorableTime) }}
          </p>
        </article>
      </section>

      <p class="restore-note">{{ status.restoreGuidance }}</p>

      <h2 class="section-heading list-heading">On-demand backups</h2>
      <div v-if="backups.length === 0" class="empty-state">No on-demand backups found.</div>
      <div v-else class="table-wrap">
        <table class="data-table">
          <caption class="sr-only">
            On-demand backups
          </caption>
          <thead>
            <tr>
              <th scope="col">Name</th>
              <th scope="col">Status</th>
              <th scope="col">Type</th>
              <th scope="col">Created</th>
              <th scope="col">Size</th>
            </tr>
          </thead>
          <tbody>
            <tr v-for="backup in backups" :key="backup.arn">
              <td>
                <div class="cell-name">
                  <span>{{ backup.name }}</span>
                </div>
                <div class="cell-code">{{ backup.arn }}</div>
              </td>
              <td>
                <span class="badge">{{ backup.status }}</span>
              </td>
              <td>{{ backup.type }}</td>
              <td>{{ formatBackupTime(backup.createdAt) }}</td>
              <td>{{ formatBackupSize(backup.sizeBytes) }}</td>
            </tr>
          </tbody>
        </table>
      </div>
    </template>
  </AppShell>
</template>

<style scoped>
.restore-note {
  margin: 18px 0;
  color: var(--muted);
  font-size: 13px;
}

.list-heading {
  margin-bottom: 10px;
}
</style>
