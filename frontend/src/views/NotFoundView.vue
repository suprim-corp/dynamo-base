<script setup lang="ts">
import { RouterLink } from 'vue-router'
import { isSessionValid } from '../lib/auth'
</script>

<template>
  <main class="not-found">
    <div class="panel">
      <p class="code">404</p>
      <h1 class="title">Page not found</h1>
      <p class="detail">The page you requested does not exist in the admin interface.</p>
      <RouterLink class="link" :to="isSessionValid() ? '/' : '/login'">
        {{ isSessionValid() ? 'Back to overview' : 'Go to sign in' }}
      </RouterLink>
    </div>
  </main>
</template>

<style scoped>
.not-found {
  min-height: 100vh;
  display: grid;
  place-items: center;
  padding: 24px;
}

.panel {
  max-width: 420px;
  text-align: center;
}

.code {
  margin: 0;
  font-family: var(--mono);
  color: var(--muted);
  font-size: 14px;
}

.title {
  margin: 6px 0 8px;
  font-size: 24px;
}

.detail {
  margin: 0 0 18px;
  color: var(--muted);
}

.link {
  font-weight: 600;
}
</style>
