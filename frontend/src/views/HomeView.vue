<script setup lang="ts">
import AppShell from '../components/AppShell.vue'
import { useOverview } from '../composables/useOverview'

const {
  loading,
  error,
  healthOk,
  healthMessage,
  settings,
  collectionCount,
  appName,
  signedInAs,
  services,
  load,
} = useOverview()
</script>

<template>
  <AppShell :app-name="appName">
    <div class="page-head">
      <div>
        <h1 class="page-title">Overview</h1>
        <p class="page-subtitle">Server status and configuration at a glance.</p>
      </div>
      <button type="button" class="btn-secondary" :disabled="loading" @click="load">
        {{ loading ? 'Refreshing…' : 'Refresh' }}
      </button>
    </div>

    <div v-if="error" class="alert" role="alert">
      <span>{{ error }}</span>
      <button type="button" class="btn-link" @click="load">Retry</button>
    </div>

    <p v-if="loading" class="loading" aria-busy="true">Loading overview…</p>

    <section v-else class="cards" aria-label="Server overview">
      <article class="card">
        <p class="card-label">API status</p>
        <p class="card-value status">
          <span class="dot" :class="{ ok: healthOk, bad: !healthOk }" aria-hidden="true"></span>
          {{ healthOk ? 'Healthy' : 'Unreachable' }}
        </p>
        <p class="card-detail">{{ healthMessage }}</p>
      </article>

      <article class="card">
        <p class="card-label">Collections</p>
        <p class="card-value">{{ collectionCount === null ? '—' : collectionCount }}</p>
        <p class="card-detail">Total collections on this server</p>
      </article>

      <article class="card">
        <p class="card-label">Application</p>
        <p class="card-value">{{ appName }}</p>
        <p class="card-detail">{{ settings?.meta.appURL || 'No application URL configured' }}</p>
      </article>

      <article class="card">
        <p class="card-label">Signed in as</p>
        <p class="card-value small">{{ signedInAs }}</p>
        <p class="card-detail">Superuser session</p>
      </article>

      <article v-if="services.length > 0" class="card wide">
        <p class="card-label">Configured services</p>
        <ul class="service-list">
          <li v-for="service in services" :key="service.label" class="service-item">
            <span class="dot" :class="{ ok: service.enabled, bad: !service.enabled }" aria-hidden="true">
            </span>
            <span>{{ service.label }}</span>
            <span class="service-state">{{ service.enabled ? 'Configured' : 'Not configured' }}</span>
          </li>
        </ul>
      </article>
    </section>
  </AppShell>
</template>

<style scoped>
.page-head {
  display: flex;
  align-items: flex-start;
  justify-content: space-between;
  gap: 16px;
  margin-bottom: 24px;
  flex-wrap: wrap;
}

.page-title {
  margin: 0;
  font-size: 26px;
  line-height: 1.25;
}

.page-subtitle {
  margin: 4px 0 0;
  color: var(--muted);
}

.alert {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding: 10px 12px;
  margin-bottom: 16px;
  border: 1px solid var(--danger-border);
  background: var(--danger-bg);
  color: var(--danger);
  border-radius: 8px;
}

.btn-link {
  background: none;
  border: 0;
  color: inherit;
  text-decoration: underline;
  cursor: pointer;
  font-weight: 600;
  padding: 0;
}

.btn-secondary {
  border: 1px solid var(--border);
  background: var(--surface);
  color: var(--text);
  border-radius: 8px;
  padding: 8px 14px;
  font-weight: 500;
  cursor: pointer;
}

.btn-secondary:hover:not(:disabled) {
  background: var(--bg);
}

.btn-secondary:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}

.loading {
  color: var(--muted);
}

.cards {
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(240px, 1fr));
  gap: 16px;
}

.card {
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: var(--radius);
  box-shadow: var(--shadow);
  padding: 18px 20px;
  min-width: 0;
}

.card.wide {
  grid-column: 1 / -1;
}

.card-label {
  margin: 0 0 8px;
  color: var(--muted);
  font-size: 13px;
  font-weight: 500;
}

.card-value {
  margin: 0;
  font-size: 24px;
  font-weight: 600;
  line-height: 1.3;
  overflow-wrap: anywhere;
}

.card-value.small {
  font-size: 16px;
}

.card-detail {
  margin: 6px 0 0;
  color: var(--muted);
  font-size: 13px;
  overflow-wrap: anywhere;
}

.status {
  display: flex;
  align-items: center;
  gap: 8px;
}

.dot {
  width: 9px;
  height: 9px;
  border-radius: 50%;
  display: inline-block;
  flex: none;
}

.dot.ok {
  background: var(--success);
}

.dot.bad {
  background: var(--danger);
}

.service-list {
  list-style: none;
  margin: 0;
  padding: 0;
  display: grid;
  grid-template-columns: repeat(auto-fit, minmax(220px, 1fr));
  gap: 10px 24px;
}

.service-item {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 14px;
}

.service-state {
  margin-left: auto;
  color: var(--muted);
  font-size: 13px;
}

@media (max-width: 560px) {
  .page-title {
    font-size: 22px;
  }
}
</style>
