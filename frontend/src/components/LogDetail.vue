<script setup lang="ts">
import { logDetailEntries } from '../lib/log_format'
import type { LogEntry } from '../lib/logs'

defineProps<{
  entry: LogEntry
}>()

const emit = defineEmits<{
  close: []
}>()
</script>

<template>
  <aside class="log-detail" aria-label="Log entry details">
    <div class="log-detail-head">
      <h2 class="section-heading">Log entry</h2>
      <button type="button" class="btn-row" @click="emit('close')">Close</button>
    </div>
    <dl class="detail-list">
      <div>
        <dt>ID</dt>
        <dd class="cell-code">{{ entry.id }}</dd>
      </div>
      <div>
        <dt>Level</dt>
        <dd>{{ entry.level }}</dd>
      </div>
      <div>
        <dt>Created</dt>
        <dd>{{ entry.created }}</dd>
      </div>
      <div>
        <dt>Message</dt>
        <dd>{{ entry.message || '(no message)' }}</dd>
      </div>
      <div v-for="[key, value] in logDetailEntries(entry)" :key="key">
        <dt>{{ key }}</dt>
        <dd class="cell-code">{{ value }}</dd>
      </div>
    </dl>
  </aside>
</template>

<style scoped>
.log-detail {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
  padding: 16px 18px;
  margin-bottom: 16px;
}

.log-detail-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  margin-bottom: 8px;
}

.detail-list {
  margin: 0;
  display: grid;
  gap: 8px;
}

.detail-list dt {
  font-size: 12px;
  color: var(--muted);
  text-transform: uppercase;
  letter-spacing: 0.02em;
}

.detail-list dd {
  margin: 0;
  overflow-wrap: anywhere;
  white-space: pre-wrap;
}
</style>
