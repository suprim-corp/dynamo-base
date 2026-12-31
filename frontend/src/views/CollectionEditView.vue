<script setup lang="ts">
import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, RouterLink, useRoute, useRouter } from 'vue-router'
import AppShell from '../components/AppShell.vue'
import CollectionFieldsEditor from '../components/CollectionFieldsEditor.vue'
import CollectionRulesEditor from '../components/CollectionRulesEditor.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import { useCollectionForm } from '../composables/useCollectionForm'
import { fetchAppName } from '../lib/app_brand'
import { detectDestructiveChanges, type DestructiveChanges } from '../lib/collection_form'
import { destructiveCopy } from '../lib/destructive_copy'

const route = useRoute()
const router = useRouter()
const appName = ref('DynamoBase')

const {
  form,
  collections,
  exists,
  isSystem,
  currentId,
  originalFields,
  loading,
  saving,
  loadError,
  saveError,
  savedMessage,
  nameError,
  typeError,
  fieldsError,
  fieldErrorsMap,
  ruleErrors,
  isDirty,
  loadNew,
  loadExisting,
  validate,
  save,
} = useCollectionForm()

async function syncRoute(): Promise<void> {
  const routeParam = route.params.collection
  const id = typeof routeParam === 'string' ? routeParam : ''
  const duplicate = typeof route.query.duplicate === 'string' ? route.query.duplicate : ''
  if (id === '' || duplicate !== '') {
    await loadNew(duplicate || undefined)
    return
  }
  if (id === currentId.value) {
    return
  }
  await loadExisting(id)
}

watch(
  () => [route.params.collection, route.query.duplicate],
  () => {
    void syncRoute()
  },
  { immediate: true },
)

const pendingDestructive = ref<DestructiveChanges | null>(null)
const destructiveDialog = computed(() => destructiveCopy(pendingDestructive.value))

async function persist(): Promise<void> {
  const result = await save()
  if (result && result.created) {
    await router.replace({ name: 'collection-edit', params: { collection: result.id } })
  }
}

async function submit(): Promise<void> {
  if (!validate()) {
    return
  }
  if (exists.value) {
    const changes = detectDestructiveChanges(originalFields.value, form.fields)
    if (changes) {
      pendingDestructive.value = changes
      return
    }
  }
  await persist()
}

async function confirmDestructiveSave(): Promise<void> {
  pendingDestructive.value = null
  await persist()
}

function cancelDestructiveSave(): void {
  if (!saving.value) {
    pendingDestructive.value = null
  }
}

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

onMounted(() => {
  window.addEventListener('beforeunload', handleBeforeUnload)
  void fetchAppName().then((name) => {
    appName.value = name
  })
})

onBeforeUnmount(() => {
  window.removeEventListener('beforeunload', handleBeforeUnload)
})
</script>

<template>
  <AppShell :app-name="appName">
    <div class="editor-layout">
      <div class="editor-top">
        <RouterLink class="back-link" :to="{ name: 'collections' }">← Collections</RouterLink>
        <RouterLink v-if="exists && currentId" class="btn-row"
          :to="{ name: 'records', params: { collection: currentId } }">
          View records
        </RouterLink>
      </div>

      <div class="page-head">
        <div>
          <h1 class="page-title">
            {{ exists ? 'Edit collection' : 'New collection' }}
            <span v-if="isSystem" class="badge">System</span>
          </h1>
          <p class="page-subtitle">
            {{
              exists
                ? 'Update the schema and access rules for this collection.'
                : 'Create a collection and define its fields and access rules.'
            }}
          </p>
        </div>
      </div>

      <p v-if="savedMessage" class="alert success" role="status">{{ savedMessage }}</p>
      <div v-if="saveError" class="alert alert-row" role="alert">
        <span>{{ saveError }}</span>
      </div>

      <p v-if="loading" class="hint" aria-busy="true">Loading collection…</p>

      <div v-else-if="loadError" class="alert alert-row" role="alert">
        <span>{{ loadError }}</span>
        <button type="button" class="btn-link" @click="syncRoute">Retry</button>
      </div>

      <form v-else novalidate @submit.prevent="submit">
        <section class="form-section">
          <h2 class="section-heading">Collection details</h2>
          <p class="section-hint">Choose a unique name and the collection type.</p>
          <div class="basic-grid">
            <div class="field">
              <label for="collection-name">Name</label>
              <input
                id="collection-name"
                v-model="form.name"
                name="name"
                type="text"
                autocomplete="off"
                spellcheck="false"
                :disabled="isSystem"
                :aria-invalid="Boolean(nameError)"
                @input="nameError = ''"
              />
              <p v-if="isSystem" class="option-hint">System collections cannot be renamed.</p>
              <p v-if="nameError" class="field-error" role="alert">{{ nameError }}</p>
            </div>
            <div class="field">
              <label for="collection-type">Type</label>
              <select
                id="collection-type"
                v-model="form.type"
                name="type"
                :disabled="exists"
                :aria-invalid="Boolean(typeError)"
              >
                <option value="base">Base</option>
                <option value="auth">Auth</option>
              </select>
              <p v-if="exists" class="option-hint">Type cannot be changed after creation.</p>
              <p v-if="typeError" class="field-error" role="alert">{{ typeError }}</p>
            </div>
          </div>
        </section>

        <section class="form-section">
          <h2 class="section-heading">Fields</h2>
          <p class="section-hint">
            Define the record fields. System fields are managed by the server and shown read-only.
          </p>
          <CollectionFieldsEditor
            v-model:fields="form.fields"
            :targets="collections"
            :errors="fieldErrorsMap"
            :section-error="fieldsError"
          />
        </section>

        <section class="form-section">
          <h2 class="section-heading">API rules</h2>
          <p class="section-hint">
            Locked rules restrict access to superusers; unlocked rules are filter expressions.
          </p>
          <CollectionRulesEditor v-model="form.rules" :errors="ruleErrors" />
        </section>

        <div class="form-actions">
          <button class="btn-primary" type="submit" :disabled="saving || loading">
            {{
              saving
                ? 'Saving…'
                : exists
                  ? 'Save changes'
                  : 'Create collection'
            }}
          </button>
          <RouterLink class="btn-secondary" :to="{ name: 'collections' }">Cancel</RouterLink>
        </div>
      </form>

      <ConfirmDialog
        :open="pendingDestructive !== null"
        :title="destructiveDialog.title"
        :message="destructiveDialog.message"
        :confirm-label="destructiveDialog.confirmLabel"
        :busy="saving"
        @confirm="confirmDestructiveSave"
        @cancel="cancelDestructiveSave"
      />
    </div>
  </AppShell>
</template>
