<script setup lang="ts">
import { computed, useId } from 'vue'
import type { CollectionField } from '../lib/collections'
import type { FileFieldState, RecordFormValue } from '../lib/record_form'
import { fieldMaxSelect } from '../lib/record_values'
import FileFieldInput from './FileFieldInput.vue'
import RelationPicker from './RelationPicker.vue'

const props = defineProps<{
  field: CollectionField
  modelValue: RecordFormValue
  error?: string
  expanded?: unknown
  collectionId: string
  recordId: string
  fileToken?: string
  creating?: boolean
}>()

const emit = defineEmits<{
  'update:modelValue': [value: RecordFormValue]
}>()

const controlId = useId()
const errorId = useId()
const hintId = useId()
const multi = computed(() => fieldMaxSelect(props.field) > 1)
const maxLength = computed(() => {
  const raw = Number(props.field.max ?? 0)
  return Number.isFinite(raw) && raw > 0 ? raw : undefined
})
const selectValues = computed<string[]>(() =>
  Array.isArray(props.field.values) ? props.field.values.map(String) : [],
)
const textValue = computed(() => (typeof props.modelValue === 'string' ? props.modelValue : ''))
const listValue = computed<string[]>(() =>
  Array.isArray(props.modelValue) ? props.modelValue.map(String) : [],
)
const checkboxValue = computed(() => props.modelValue === true)
const fileValue = computed<FileFieldState>(() => {
  if (props.modelValue && typeof props.modelValue === 'object' && !Array.isArray(props.modelValue)) {
    return props.modelValue as FileFieldState
  }
  return { existing: [], removed: [], files: [] }
})
const relationValue = computed<string | string[]>(() =>
  Array.isArray(props.modelValue)
    ? props.modelValue.map(String)
    : typeof props.modelValue === 'string'
      ? props.modelValue
      : '',
)
const hint = computed(() => {
  if (props.field.type === 'password') {
    return props.creating
      ? 'Set the initial password.'
      : 'Leave blank to keep the current password.'
  }
  if (props.field.type === 'json') {
    return 'Enter valid JSON. Leave empty to clear the field.'
  }
  if (props.field.type === 'editor') {
    return 'Rich text is stored as HTML.'
  }
  if (props.field.type === 'date') {
    return 'Stored in UTC; shown in your local timezone.'
  }
  return ''
})
const hasError = computed(() => Boolean(props.error))

function update(value: RecordFormValue): void {
  emit('update:modelValue', value)
}

function onText(event: Event): void {
  update((event.target as HTMLInputElement).value)
}

function onSelect(event: Event): void {
  update((event.target as HTMLSelectElement).value)
}

function onBool(event: Event): void {
  update((event.target as HTMLInputElement).checked)
}

function onMultiChange(option: string, event: Event): void {
  const checked = (event.target as HTMLInputElement).checked
  const next = checked
    ? [...listValue.value, option]
    : listValue.value.filter((value) => value !== option)
  update(next)
}
</script>

<template>
  <div class="field record-field" :class="{ 'has-error': hasError }">
    <label :for="controlId">
      {{ field.name }}
      <span v-if="field.required" class="required-mark" aria-hidden="true">*</span>
      <span v-if="field.system" class="badge">System</span>
      <span v-if="field.hidden" class="badge">Hidden</span>
    </label>

    <template v-if="field.type === 'text' || field.type === 'email' || field.type === 'url'">
      <input
        :id="controlId"
        :type="field.type"
        :value="textValue"
        :maxlength="maxLength"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : hint ? hintId : undefined"
        @input="onText"
      />
    </template>

    <template v-else-if="field.type === 'editor'">
      <textarea
        :id="controlId"
        class="record-textarea"
        rows="6"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : hint ? hintId : undefined"
        @input="onText"
      ></textarea>
    </template>

    <template v-else-if="field.type === 'password'">
      <input
        :id="controlId"
        type="password"
        :value="textValue"
        autocomplete="new-password"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : hint ? hintId : undefined"
        @input="onText"
      />
    </template>

    <template v-else-if="field.type === 'number'">
      <input
        :id="controlId"
        type="number"
        step="any"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : undefined"
        @input="onText"
      />
    </template>

    <template v-else-if="field.type === 'bool'">
      <label class="checkbox-row" :for="controlId">
        <input
          :id="controlId"
          type="checkbox"
          :checked="checkboxValue"
          :aria-invalid="hasError || undefined"
          @change="onBool"
        />
        <span>{{ checkboxValue ? 'Yes' : 'No' }}</span>
      </label>
    </template>

    <template v-else-if="field.type === 'date'">
      <input
        :id="controlId"
        type="datetime-local"
        step="1"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : hint ? hintId : undefined"
        @input="onText"
      />
    </template>

    <template v-else-if="field.type === 'select'">
      <select
        v-if="!multi"
        :id="controlId"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        @change="onSelect"
      >
        <option value="">— Select —</option>
        <option v-for="option in selectValues" :key="option" :value="option">
          {{ option }}
        </option>
      </select>
      <div v-else class="checkbox-grid" role="group" :aria-label="field.name">
        <label v-for="option in selectValues" :key="option" class="checkbox-row">
          <input
            type="checkbox"
            :checked="listValue.includes(option)"
            @change="onMultiChange(option, $event)"
          />
          <span>{{ option }}</span>
        </label>
      </div>
    </template>

    <template v-else-if="field.type === 'json'">
      <textarea
        :id="controlId"
        class="record-textarea code"
        rows="7"
        spellcheck="false"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        :aria-describedby="hasError ? errorId : hint ? hintId : undefined"
        @input="onText"
      ></textarea>
    </template>

    <template v-else-if="field.type === 'relation'">
      <RelationPicker
        :field="field"
        :model-value="relationValue"
        :expanded="expanded"
        @update:modelValue="update"
      />
    </template>

    <template v-else-if="field.type === 'file'">
      <FileFieldInput
        :field="field"
        :model-value="fileValue"
        :collection-id="collectionId"
        :record-id="recordId"
        :file-token="fileToken"
        @update:modelValue="update"
      />
    </template>

    <template v-else>
      <input
        :id="controlId"
        type="text"
        :value="textValue"
        :aria-invalid="hasError || undefined"
        @input="onText"
      />
    </template>

    <p v-if="hint && !hasError" :id="hintId" class="option-hint">{{ hint }}</p>
    <p v-if="hasError" :id="errorId" class="field-error" role="alert">{{ error }}</p>
  </div>
</template>
