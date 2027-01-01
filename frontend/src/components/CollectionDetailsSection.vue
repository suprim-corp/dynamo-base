<script setup lang="ts">
import type { CollectionFormState } from '../lib/collection_form'

defineProps<{
  form: CollectionFormState
  exists: boolean
  isSystem: boolean
  nameError: string
  typeError: string
}>()

const emit = defineEmits<{
  clearName: []
}>()
</script>

<template>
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
          @input="emit('clearName')"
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
</template>
