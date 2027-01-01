<script setup lang="ts">
import { computed } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'
import { authState, logout } from '../lib/auth'

const props = defineProps<{
  appName?: string
}>()

const router = useRouter()
const route = useRoute()
const brand = computed(() => props.appName || 'DynamoBase')
const email = computed(() => authState.record?.email ?? '')
const collectionsActive = computed(
  () => route.path === '/collections' || route.path.startsWith('/collections/'),
)

interface NavItem {
  name: string
  label: string
  to: string
}

const operationsNav: NavItem[] = [
  { name: 'logs', label: 'Logs', to: '/logs' },
  { name: 'backups', label: 'Backups', to: '/backups' },
  { name: 'realtime', label: 'Realtime', to: '/realtime' },
  { name: 'settings', label: 'Settings', to: '/settings' },
]

async function signOut(): Promise<void> {
  logout()
  await router.replace({ name: 'login' })
}
</script>

<template>
  <div class="shell">
    <header class="shell-header">
      <div class="shell-header-inner">
        <div class="shell-left">
          <RouterLink class="brand" to="/" :aria-label="`${brand} admin overview`">
            <span class="brand-mark" aria-hidden="true">DB</span>
            <span class="brand-name">{{ brand }}</span>
            <span class="brand-badge">Admin</span>
          </RouterLink>
          <nav class="shell-nav" aria-label="Primary">
            <RouterLink
              class="nav-link"
              :class="{ active: route.name === 'home' }"
              :aria-current="route.name === 'home' ? 'page' : undefined"
              to="/"
            >
              Overview
            </RouterLink>
            <RouterLink
              class="nav-link"
              :class="{ active: collectionsActive }"
              :aria-current="collectionsActive ? 'page' : undefined"
              to="/collections"
            >
              Collections
            </RouterLink>
            <RouterLink
              v-for="item in operationsNav"
              :key="item.name"
              class="nav-link"
              :class="{ active: route.name === item.name }"
              :aria-current="route.name === item.name ? 'page' : undefined"
              :to="item.to"
            >
              {{ item.label }}
            </RouterLink>
          </nav>
        </div>
        <div class="account">
          <span v-if="email" class="account-email" :title="email">{{ email }}</span>
          <button type="button" class="btn-ghost" @click="signOut">Sign out</button>
        </div>
      </div>
    </header>
    <main class="shell-main">
      <slot />
    </main>
  </div>
</template>

<style scoped>
.shell {
  min-height: 100vh;
  display: flex;
  flex-direction: column;
}

.shell-header {
  position: sticky;
  top: 0;
  z-index: 10;
  background: var(--surface);
  border-bottom: 1px solid var(--border);
}

.shell-header-inner {
  max-width: 1120px;
  margin: 0 auto;
  padding: 0 24px;
  min-height: 60px;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 16px;
  flex-wrap: wrap;
}

.shell-left {
  display: flex;
  align-items: center;
  gap: 22px;
  min-width: 0;
  flex-wrap: wrap;
}

.shell-nav {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-wrap: wrap;
  min-width: 0;
}

.nav-link {
  white-space: nowrap;
  color: var(--muted);
  text-decoration: none;
  font-size: 14px;
  font-weight: 500;
  padding: 6px 10px;
  border-radius: 8px;
}

.nav-link:hover {
  color: var(--text);
  background: var(--bg);
}

.nav-link.active {
  color: var(--text);
  background: var(--bg);
}

.brand {
  display: inline-flex;
  align-items: center;
  gap: 10px;
  color: var(--text);
  text-decoration: none;
  font-weight: 600;
}

.brand-mark {
  width: 30px;
  height: 30px;
  border-radius: 8px;
  background: var(--accent);
  color: var(--accent-contrast);
  display: inline-grid;
  place-items: center;
  font-size: 12px;
  font-weight: 700;
  letter-spacing: 0.02em;
}

.brand-name {
  font-size: 16px;
}

.brand-badge {
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 1px 8px;
}

.account {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
}

.account-email {
  color: var(--muted);
  font-size: 13px;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  max-width: 240px;
}

.btn-ghost {
  background: transparent;
  border: 1px solid var(--border);
  color: var(--text);
  border-radius: 8px;
  padding: 6px 12px;
  cursor: pointer;
  font-size: 13px;
  font-weight: 500;
}

.btn-ghost:hover {
  background: var(--bg);
}

.shell-main {
  flex: 1;
  width: 100%;
  max-width: 1120px;
  margin: 0 auto;
  padding: 32px 24px 48px;
}

@media (max-width: 560px) {
  .shell-header-inner {
    padding: 8px 16px;
  }

  .shell-left {
    gap: 8px;
    width: 100%;
  }

  .shell-nav {
    width: 100%;
  }

  .shell-main {
    padding: 24px 16px 40px;
  }

  .account-email {
    max-width: 150px;
  }
}
</style>
