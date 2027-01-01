<script setup lang="ts">
import { computed } from 'vue'
import type { CollectionField } from '../lib/collections'

const props = defineProps<{
  fields: CollectionField[]
  modelValue: string[]
}>()

const emit = defineEmits<{
  'update:modelValue': [value: string[]]
}>()

const selected = computed<Record<string, true>>(() => {
  const out: Record<string, true> = {}
  for (const name of props.modelValue) {
    out[name] = true
  }
  return out
})

function toggle(name: string, checked: boolean): void {
  const next = new Set(props.modelValue)
  if (checked) {
    next.add(name)
  } else {
    next.delete(name)
  }
  const ordered = props.fields.map((field) => field.name).filter((field) => next.has(field))
  emit('update:modelValue', ordered)
}

function reset(): void {
  emit('update:modelValue', props.fields.map((field) => field.name))
}
</script>

<template>
  <details class="column-picker">
    <summary class="btn-secondary">Columns</summary>
    <div class="column-picker-panel">
      <div class="column-picker-head">
        <span>Visible columns</span>
        <button type="button" class="btn-link" @click="reset">Show all</button>
      </div>
      <label v-for="field in fields" :key="field.name" class="checkbox-row">
        <input
          type="checkbox"
          :checked="Boolean(selected[field.name])"
          @change="toggle(field.name, ($event.target as HTMLInputElement).checked)"
        />
        <span>{{ field.name === 'id' ? 'ID' : field.name }}</span>
        <span v-if="field.type === 'relation'" class="badge">relation</span>
        <span v-if="field.type === 'file'" class="badge">file</span>
      </label>
    </div>
  </details>
</template>
