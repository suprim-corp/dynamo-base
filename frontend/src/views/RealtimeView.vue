<script setup lang="ts">
import { onMounted, ref } from 'vue'
import AppShell from '../components/AppShell.vue'
import { useRealtimeMonitor } from '../composables/useRealtimeMonitor'
import { fetchAppName } from '../lib/app_brand'
import { formatLogTime } from '../lib/log_format'

const appName = ref('DynamoBase')
const { topicInput, status, statusMessage, events, paused, inputError, connected, start, stop, togglePause, clear } =
  useRealtimeMonitor()

const STATUS_LABEL: Record<string, string> = {
  idle: 'Not connected',
  connecting: 'Connecting',
  live: 'Live',
  reconnecting: 'Reconnecting',
  error: 'Error',
}

onMounted(() => {
  void fetchAppName().then((name) => {
    appName.value = name
  })
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="page-head">
      <div>
        <h1 class="page-title">Realtime monitor</h1>
        <p class="page-subtitle">
          Subscribe to collection or record topics and watch events as they arrive. Only events
          your superuser session is allowed to read are delivered.
        </p>
      </div>
      <p class="status-pill" :class="`status-${status}`" role="status">
        {{ STATUS_LABEL[status] }}
      </p>
    </div>

    <form class="filter-bar" novalidate @submit.prevent="start">
      <div class="filter-field topic-field">
        <label for="monitor-topics">Topics</label>
        <input
          id="monitor-topics"
          v-model="topicInput"
          type="text"
          autocomplete="off"
          spellcheck="false"
          placeholder="collectionId or collectionId/recordId"
          :aria-invalid="Boolean(inputError)"
        />
        <p v-if="inputError" class="field-error" role="alert">{{ inputError }}</p>
      </div>
      <button type="submit" class="btn-primary connect-button">
        {{ connected ? 'Reconnect' : 'Connect' }}
      </button>
      <button type="button" class="btn-secondary" :disabled="!connected" @click="stop">
        Disconnect
      </button>
      <button type="button" class="btn-secondary" :disabled="!connected" @click="togglePause">
        {{ paused ? 'Resume feed' : 'Pause feed' }}
      </button>
      <button type="button" class="btn-secondary" :disabled="events.length === 0" @click="clear">
        Clear
      </button>
    </form>

    <p v-if="statusMessage" class="alert" role="alert">{{ statusMessage }}</p>

    <div v-if="events.length === 0" class="empty-state">
      {{ connected ? 'Waiting for events…' : 'Connect to a topic to start receiving events.' }}
    </div>

    <ol v-else class="event-feed" aria-label="Realtime events">
      <li v-for="event in events" :key="event.seq" class="event-item">
        <div class="event-head">
          <span class="badge">{{ event.action }}</span>
          <span class="cell-code">{{ event.topic }}</span>
          <span v-if="event.recordId" class="cell-code">{{ event.recordId }}</span>
          <time class="event-time" :datetime="event.receivedAt">
            {{ formatLogTime(event.receivedAt) }}
          </time>
        </div>
        <pre class="event-body">{{ event.raw }}</pre>
      </li>
    </ol>
  </AppShell>
</template>

<style scoped>
.topic-field input {
  min-width: 320px;
}

.connect-button {
  width: auto;
  padding: 9px 16px;
}

.status-pill {
  margin: 0;
  padding: 4px 12px;
  border: 1px solid var(--border);
  border-radius: 999px;
  font-size: 13px;
  color: var(--muted);
}

.status-pill.status-live {
  color: var(--success);
  border-color: var(--success);
}

.status-pill.status-error {
  color: var(--danger);
  border-color: var(--danger);
}

.event-feed {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  gap: 10px;
}

.event-item {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  padding: 12px 14px;
}

.event-head {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
  margin-bottom: 8px;
}

.event-time {
  margin-left: auto;
  color: var(--muted);
  font-size: 12px;
}

.event-body {
  margin: 0;
  font-family: var(--mono);
  font-size: 12px;
  white-space: pre-wrap;
  overflow-wrap: anywhere;
}

@media (max-width: 560px) {
  .topic-field input {
    min-width: 0;
    width: 100%;
  }
}
</style>
