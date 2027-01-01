<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref } from 'vue'
import { onBeforeRouteLeave } from 'vue-router'
import AppShell from '../components/AppShell.vue'
import SettingsAppSections from '../components/settings/SettingsAppSections.vue'
import SettingsAuthSections from '../components/settings/SettingsAuthSections.vue'
import SettingsLimitSections from '../components/settings/SettingsLimitSections.vue'
import { useSettingsForm } from '../composables/useSettingsForm'

const {
  form,
  settings,
  loading,
  saving,
  loadError,
  saveError,
  savedMessage,
  errors,
  isDirty,
  load,
  reset,
  save,
} = useSettingsForm()

const appName = ref('DynamoBase')

function handleBeforeUnload(event: BeforeUnloadEvent): void {
  if (!isDirty.value) {
    return
  }
  event.preventDefault()
  event.returnValue = ''
}

onBeforeRouteLeave(() => {
  if (!isDirty.value) {
    return true
  }
  return window.confirm('You have unsaved changes. Discard them and leave this page?')
})

onMounted(async () => {
  window.addEventListener('beforeunload', handleBeforeUnload)
  await load()
  if (settings.value) {
    appName.value = settings.value.meta.appName
  }
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', handleBeforeUnload)
})

async function submit(): Promise<void> {
  const saved = await save()
  if (saved && settings.value) {
    appName.value = settings.value.meta.appName
  }
}
</script>

<template>
  <AppShell :app-name="appName">
    <div class="editor-layout">
      <div class="page-head">
        <div>
          <h1 class="page-title">Settings</h1>
          <p class="page-subtitle">
            Runtime configuration. Secrets such as mail and storage credentials stay in
            environment variables and are never shown here.
          </p>
        </div>
      </div>

      <p v-if="savedMessage" class="alert success" role="status">{{ savedMessage }}</p>
      <div v-if="saveError" class="alert alert-row" role="alert">
        <span>{{ saveError }}</span>
      </div>

      <p v-if="loading" class="hint" aria-busy="true">Loading settings…</p>

      <div v-else-if="loadError" class="alert alert-row" role="alert">
        <span>{{ loadError }}</span>
        <button type="button" class="btn-link" @click="load">Retry</button>
      </div>

      <form v-else novalidate @submit.prevent="submit">
        <SettingsAppSections :form="form" :errors="errors" />
        <SettingsLimitSections :form="form" :errors="errors" />
        <SettingsAuthSections :form="form" :errors="errors" :settings="settings" />

        <div class="form-actions">
          <button type="submit" class="btn-primary" :disabled="saving || !isDirty">
            {{ saving ? 'Saving…' : 'Save settings' }}
          </button>
          <button type="button" class="btn-secondary" :disabled="saving || !isDirty" @click="reset">
            Discard changes
          </button>
        </div>
      </form>
    </div>
  </AppShell>
</template>
