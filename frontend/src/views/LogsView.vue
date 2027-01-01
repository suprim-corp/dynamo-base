<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AppShell from '../components/AppShell.vue'
import LogDetail from '../components/LogDetail.vue'
import { useLogs } from '../composables/useLogs'
import { fetchAppName } from '../lib/app_brand'
import { formatLogTime, logLevelClass, logSummary } from '../lib/log_format'
import { LOG_LEVELS, type LogEntry } from '../lib/logs'

const appName = ref('DynamoBase')
const selected = ref<LogEntry | null>(null)
const { filters, items, loading, error, fieldErrors, pageIndex, canPrev, canNext, apply, next, prev, reset } =
  useLogs()

async function submit(): Promise<void> {
  selected.value = null
  await apply()
}

async function clear(): Promise<void> {
  selected.value = null
  await reset()
}

async function goPrev(): Promise<void> {
  selected.value = null
  await prev()
}

async function goNext(): Promise<void> {
  selected.value = null
  await next()
}

onMounted(() => {
  void fetchAppName().then((name) => {
    appName.value = name
  })
  void apply()
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="page-head">
      <div>
        <h1 class="page-title">Logs</h1>
        <p class="page-subtitle">
          Structured operational logs. Values are shown as plain text and never contain secrets.
        </p>
      </div>
    </div>

    <form class="filter-bar" novalidate @submit.prevent="submit">
      <div class="filter-field">
        <label for="log-level">Level</label>
        <select id="log-level" v-model="filters.level">
          <option value="">All levels</option>
          <option v-for="level in LOG_LEVELS" :key="level" :value="level">{{ level }}</option>
        </select>
        <p v-if="fieldErrors.level" class="field-error" role="alert">{{ fieldErrors.level }}</p>
      </div>
      <div class="filter-field">
        <label for="log-from">From</label>
        <input id="log-from" v-model="filters.from" type="datetime-local" />
        <p v-if="fieldErrors.from" class="field-error" role="alert">{{ fieldErrors.from }}</p>
      </div>
      <div class="filter-field">
        <label for="log-to">To</label>
        <input id="log-to" v-model="filters.to" type="datetime-local" />
        <p v-if="fieldErrors.to" class="field-error" role="alert">{{ fieldErrors.to }}</p>
      </div>
      <button type="submit" class="btn-primary apply-button" :disabled="loading">Apply</button>
      <button type="button" class="btn-secondary" :disabled="loading" @click="clear">Reset</button>
    </form>

    <div v-if="error" class="alert alert-row" role="alert">
      <span>{{ error }}</span>
      <button type="button" class="btn-link" @click="submit">Retry</button>
    </div>

    <LogDetail v-if="selected" :entry="selected" @close="selected = null" />

    <p v-if="loading" class="hint" aria-busy="true">Loading logs…</p>

    <div v-else-if="items.length === 0 && !error" class="empty-state">
      No log entries match these filters.
    </div>

    <div v-else-if="items.length > 0" class="table-wrap">
      <table class="data-table">
        <caption class="sr-only">
          Log entries
        </caption>
        <thead>
          <tr>
            <th scope="col">Time</th>
            <th scope="col">Level</th>
            <th scope="col">Message</th>
            <th scope="col">Details</th>
          </tr>
        </thead>
        <tbody>
          <tr v-for="entry in items" :key="entry.id">
            <td class="cell-code">{{ formatLogTime(entry.created) }}</td>
            <td>
              <span class="badge" :class="logLevelClass(entry.level)">{{ entry.level }}</span>
            </td>
            <td class="log-message">{{ logSummary(entry) }}</td>
            <td>
              <button type="button" class="btn-row" @click="selected = entry">View</button>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <nav v-if="canPrev || canNext" class="pager" aria-label="Log pages">
      <button type="button" class="btn-secondary" :disabled="!canPrev || loading" @click="goPrev">
        Previous
      </button>
      <span class="pager-info">Page {{ pageIndex + 1 }}</span>
      <button type="button" class="btn-secondary" :disabled="!canNext || loading" @click="goNext">
        Next
      </button>
    </nav>
  </AppShell>
</template>

<style scoped>
.apply-button {
  width: auto;
  padding: 9px 16px;
}

.log-message {
  overflow-wrap: anywhere;
}

.badge.level-error {
  color: var(--danger);
  border-color: var(--danger);
}

.badge.level-warn {
  color: #b54708;
  border-color: #b54708;
}

.pager {
  display: flex;
  align-items: center;
  gap: 12px;
  margin-top: 16px;
}

.pager-info {
  color: var(--muted);
  font-size: 13px;
}
</style>
