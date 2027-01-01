<script setup lang="ts">
import { RouterLink } from 'vue-router'
import AppShell from '../components/AppShell.vue'
import ConfirmDialog from '../components/ConfirmDialog.vue'
import RecordFieldInput from '../components/RecordFieldInput.vue'
import { useRecordEditorPage } from '../composables/useRecordEditorPage'

const {
  appName, collection, record, recordId, values, fields, exists,
  loading, loadError, saving, deleting, saveError, savedMessage,
  fieldErrorsMap, fileToken, fileTokenError, pendingDelete,
  remoteNotice, remoteDeleted, collectionKey, setFieldValue,
  saveRecord, confirmDelete, cancelDelete, reloadFromServer,
} = useRecordEditorPage()
</script>

<template>
  <AppShell :app-name="appName">
    <div class="editor-layout">
      <div class="editor-top">
        <RouterLink
          :to="{ name: 'records', params: { collection: collectionKey } }"
          class="back-link"
        >
          ← Records
        </RouterLink>
      </div>

      <div class="page-head">
        <div>
          <h1 class="page-title">{{ exists ? 'Edit record' : 'New record' }}</h1>
          <p class="page-subtitle">
            {{ collection ? collection.name : 'Record editor' }}
          </p>
        </div>
      </div>

      <p v-if="savedMessage" class="alert success" role="status">{{ savedMessage }}</p>
      <div v-if="saveError" class="alert alert-row" role="alert">
        <span>{{ saveError }}</span>
      </div>
      <div v-if="loadError" class="alert alert-row" role="alert">
        <span>{{ loadError }}</span>
        <RouterLink
          class="btn-link"
          :to="{ name: 'records', params: { collection: collectionKey } }"
        >
          Back to records
        </RouterLink>
      </div>
      <div v-if="remoteNotice" class="alert alert-row" role="status">
        <span>{{ remoteNotice }}</span>
        <button
          v-if="!remoteDeleted"
          type="button"
          class="btn-link"
          @click="reloadFromServer"
        >
          Discard changes and reload
        </button>
      </div>
      <div v-if="fileTokenError" class="alert alert-row" role="alert">
        <span>{{ fileTokenError }}</span>
      </div>

      <p v-if="loading" class="hint" aria-busy="true">Loading record…</p>

      <form v-else-if="collection" novalidate @submit.prevent="saveRecord">
        <section class="form-section">
          <h2 class="section-heading">Record details</h2>
          <p class="section-hint">
            System metadata is managed by the server and shown read-only.
          </p>
          <dl v-if="record" class="record-meta">
            <div>
              <dt>ID</dt>
              <dd class="cell-code">{{ record.id }}</dd>
            </div>
            <div>
              <dt>Created</dt>
              <dd>{{ record.created || '—' }}</dd>
            </div>
            <div>
              <dt>Updated</dt>
              <dd>{{ record.updated || '—' }}</dd>
            </div>
          </dl>
          <p v-else class="option-hint">The record ID is generated when you save.</p>
        </section>

        <section class="form-section">
          <h2 class="section-heading">Fields</h2>
          <p class="section-hint">Edit the values for this record. Required fields are marked.</p>
          <p v-if="fields.length === 0" class="empty-state">
            This collection has no editable fields.
          </p>
          <div v-else class="record-form-fields">
            <RecordFieldInput
              v-for="field in fields"
              :key="field.name"
              :field="field"
              :model-value="values[field.name] ?? null"
              :error="fieldErrorsMap[field.name]"
              :expanded="record?.expand?.[field.name]"
              :collection-id="collection.id"
              :record-id="recordId"
              :file-token="fileToken"
              :creating="!exists"
              @update:modelValue="setFieldValue(field.name, $event)"
            />
          </div>
        </section>

        <div class="form-actions">
          <button
            class="btn-primary"
            type="submit"
            :disabled="saving || loading || remoteDeleted"
          >
            {{
              saving
                ? 'Saving…'
                : exists
                  ? 'Save changes'
                  : 'Create record'
            }}
          </button>
          <RouterLink
            class="btn-secondary"
            :to="{ name: 'records', params: { collection: collectionKey } }"
          >
            Cancel
          </RouterLink>
          <button
            v-if="exists"
            type="button"
            class="btn-danger-outline"
            :disabled="deleting || saving"
            @click="pendingDelete = true"
          >
            Delete record
          </button>
        </div>
      </form>

      <ConfirmDialog
        :open="pendingDelete"
        title="Delete record"
        :message="`Permanently delete record '${recordId}'? This cannot be undone.`"
        confirm-label="Delete record"
        :busy="deleting"
        @confirm="confirmDelete"
        @cancel="cancelDelete"
      />
    </div>
  </AppShell>
</template>
