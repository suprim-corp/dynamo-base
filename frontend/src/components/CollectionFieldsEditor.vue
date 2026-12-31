<script setup lang="ts">
import {
  createField,
  fieldTypeLabel,
  replaceFieldType,
  type EditableField,
} from '../lib/collection_field_types'
import type { CollectionRecord } from '../lib/collections'
import FieldCard from './fields/FieldCard.vue'

const fields = defineModel<EditableField[]>('fields', { required: true })

const props = defineProps<{
  targets: CollectionRecord[]
  errors?: Record<string, string>
  sectionError?: string
}>()

function addField(): void {
  const names = new Set<string>()
  for (const field of fields.value) {
    names.add(String(field.name ?? ''))
  }
  let index = 1
  while (names.has(`field${index}`)) {
    index += 1
  }
  fields.value.push(createField('text', `field${index}`))
}

function removeField(index: number): void {
  const field = fields.value[index]
  if (!field || field.system) {
    return
  }
  fields.value.splice(index, 1)
}

function canMove(index: number, delta: number): boolean {
  const current = fields.value[index]
  const other = fields.value[index + delta]
  return Boolean(current && other && !current.system && !other.system)
}

function moveField(index: number, delta: number): void {
  if (!canMove(index, delta)) {
    return
  }
  const next = index + delta
  const current = fields.value[index]
  fields.value[index] = fields.value[next]
  fields.value[next] = current
}

function changeType(index: number, nextType: string): void {
  const current = fields.value[index]
  if (!current || current.system) {
    return
  }
  fields.value.splice(index, 1, replaceFieldType(current, nextType))
}
</script>

<template>
  <div class="fields-editor">
    <div v-if="props.sectionError" class="alert" role="alert">{{ props.sectionError }}</div>

    <p v-if="fields.length === 0" class="empty">
      No fields yet. Add a field to define the record data for this collection.
    </p>

    <template v-for="(field, index) in fields" :key="field.clientKey">
      <div v-if="field.system" class="system-field">
        <span class="system-name">{{ field.name }}</span>
        <span class="badge">{{ fieldTypeLabel(field.type) }}</span>
        <span class="badge">System</span>
        <span class="system-note">Managed by the server; read-only.</span>
      </div>
      <FieldCard
        v-else
        :field="field"
        :targets="props.targets"
        :error="props.errors?.[field.clientKey]"
        :can-move-up="canMove(index, -1)"
        :can-move-down="canMove(index, 1)"
        @move-up="moveField(index, -1)"
        @move-down="moveField(index, 1)"
        @remove="removeField(index)"
        @change-type="changeType(index, $event)"
      />
    </template>

    <div class="fields-footer">
      <button type="button" class="btn-secondary" @click="addField">Add field</button>
    </div>
  </div>
</template>

<style scoped>
.fields-editor {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.empty {
  margin: 0;
  padding: 18px;
  border: 1px dashed var(--border);
  border-radius: 10px;
  color: var(--muted);
  font-size: 14px;
}

.system-field {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  padding: 10px 14px;
  border: 1px solid var(--border);
  border-radius: 10px;
  background: var(--surface);
  font-size: 13px;
}

.system-name {
  font-family: var(--mono);
  font-weight: 600;
}

.system-note {
  color: var(--muted);
  margin-left: auto;
}

.badge {
  font-size: 11px;
  font-weight: 600;
  color: var(--muted);
  border: 1px solid var(--border);
  border-radius: 999px;
  padding: 1px 8px;
  white-space: nowrap;
}

.fields-footer {
  display: flex;
  justify-content: flex-start;
}
</style>
