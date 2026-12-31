<script setup lang="ts">
import { canIndexField, FIELD_TYPES, fieldTypeLabel, type EditableField } from '../../lib/collection_field_types'
import { fieldBool, fieldText, setFieldBool, setFieldText } from '../../lib/collection_field_input'
import type { CollectionRecord } from '../../lib/collections'
import FieldComplexOptions from './FieldComplexOptions.vue'
import FieldScalarOptions from './FieldScalarOptions.vue'

defineProps<{
  field: EditableField
  targets: CollectionRecord[]
  error?: string
  canMoveUp: boolean
  canMoveDown: boolean
}>()

const emit = defineEmits<{
  'move-up': []
  'move-down': []
  remove: []
  'change-type': [type: string]
}>()

function onTypeChange(event: Event): void {
  const target = event.target as HTMLSelectElement
  emit('change-type', target.value)
}
</script>

<template>
  <article class="field-card" :class="{ invalid: Boolean(error) }">
    <header class="field-head">
      <div class="field-title">
        <h3 class="field-title-text">{{ field.name || 'Untitled field' }}</h3>
        <span class="badge">{{ fieldTypeLabel(field.type) }}</span>
      </div>
      <div class="field-actions">
        <button
          type="button"
          class="btn-small"
          :disabled="!canMoveUp"
          :aria-label="`Move ${field.name || 'field'} up`"
          @click="emit('move-up')"
        >
          Move up
        </button>
        <button
          type="button"
          class="btn-small"
          :disabled="!canMoveDown"
          :aria-label="`Move ${field.name || 'field'} down`"
          @click="emit('move-down')"
        >
          Move down
        </button>
        <button
          type="button"
          class="btn-small danger"
          :aria-label="`Remove ${field.name || 'field'}`"
          @click="emit('remove')"
        >
          Remove
        </button>
      </div>
    </header>

    <p v-if="error" class="field-error" role="alert">{{ error }}</p>

    <div class="field-base">
      <label class="option-field" :for="`field-name-${field.clientKey}`">
        Name
        <input
          :id="`field-name-${field.clientKey}`"
          type="text"
          :value="fieldText(field, 'name')"
          autocomplete="off"
          spellcheck="false"
          :aria-invalid="Boolean(error)"
          @input="setFieldText(field, 'name', $event)"
        />
      </label>
      <label class="option-field" :for="`field-type-${field.clientKey}`">
        Type
        <select
          :id="`field-type-${field.clientKey}`"
          :value="field.type"
          @change="onTypeChange"
        >
          <option v-for="entry in FIELD_TYPES" :key="entry.value" :value="entry.value">
            {{ entry.label }}
          </option>
        </select>
      </label>
    </div>

    <div class="option-checks">
      <label class="option-check">
        <input
          type="checkbox"
          :checked="fieldBool(field, 'required')"
          @change="setFieldBool(field, 'required', $event)"
        />
        Required
      </label>
      <label class="option-check">
        <input
          type="checkbox"
          :checked="fieldBool(field, 'hidden')"
          @change="setFieldBool(field, 'hidden', $event)"
        />
        Hidden
      </label>
      <label v-if="canIndexField(field)" class="option-check">
        <input
          type="checkbox"
          :checked="fieldBool(field, 'indexed')"
          @change="setFieldBool(field, 'indexed', $event)"
        />
        Indexed
      </label>
    </div>
    <p v-if="canIndexField(field)" class="option-hint">
      Indexed fields add a DynamoDB index used for filtering and sorting.
    </p>

    <FieldScalarOptions :field="field" />
    <FieldComplexOptions :field="field" :targets="targets" />
  </article>
</template>

<style scoped>
.field-card {
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 16px;
  background: var(--surface);
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.field-card.invalid {
  border-color: var(--danger);
}

.field-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.field-title {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}

.field-title-text {
  margin: 0;
  font-size: 15px;
  overflow-wrap: anywhere;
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

.field-actions {
  display: flex;
  gap: 6px;
  flex-wrap: wrap;
}

.btn-small {
  border: 1px solid var(--border);
  background: transparent;
  color: var(--text);
  border-radius: 6px;
  padding: 4px 9px;
  font-size: 12px;
  cursor: pointer;
}

.btn-small:hover:not(:disabled) {
  background: var(--bg);
}

.btn-small.danger {
  color: var(--danger);
}

.btn-small:disabled {
  opacity: 0.45;
  cursor: not-allowed;
}

.field-base {
  display: grid;
  grid-template-columns: minmax(0, 1fr) 180px;
  gap: 12px;
}

@media (max-width: 560px) {
  .field-base {
    grid-template-columns: 1fr;
  }
}
</style>
