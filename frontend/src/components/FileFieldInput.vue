<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, useId, watch } from 'vue'
import type { CollectionField } from '../lib/collections'
import { isImageFilename, formatBytes } from '../lib/record_format'
import type { FileFieldState } from '../lib/record_form'
import { fieldMaxSelect } from '../lib/record_values'
import { fileURL } from '../lib/records'

const props = defineProps<{
  field: CollectionField
  modelValue: FileFieldState
  collectionId: string
  recordId: string
  fileToken?: string
}>()

const emit = defineEmits<{
  'update:modelValue': [value: FileFieldState]
}>()

const inputId = useId()
const inputRef = ref<HTMLInputElement | null>(null)
const inputError = ref('')
const previews = reactive(new Map<File, string>())
const maxSelect = computed(() => fieldMaxSelect(props.field))
const multi = computed(() => maxSelect.value > 1)
const kept = computed(() =>
  props.modelValue.existing.filter((name) => !props.modelValue.removed.includes(name)),
)
const removed = computed(() =>
  props.modelValue.existing.filter((name) => props.modelValue.removed.includes(name)),
)
const mimeTypes = computed<string[]>(() => {
  const list = props.field.mimeTypes
  return Array.isArray(list) ? list.map(String) : []
})
const accept = computed(() => mimeTypes.value.join(','))
const maxSize = computed(() => {
  const raw = Number(props.field.maxSize ?? 0)
  return Number.isFinite(raw) && raw > 0 ? raw : 0
})

function protectedURL(filename: string, download = false): string {
  return fileURL(props.collectionId, props.recordId, filename, {
    token: props.field.protected ? props.fileToken : undefined,
    download,
  })
}

function canPreviewExisting(filename: string): boolean {
  if (!isImageFilename(filename) || props.recordId === '') {
    return false
  }
  return !props.field.protected || Boolean(props.fileToken)
}

function canLinkExisting(): boolean {
  return props.recordId !== '' && (!props.field.protected || Boolean(props.fileToken))
}

function previewFor(file: File): string {
  if (!isImageFilename(file.name)) {
    return ''
  }
  return previews.get(file) ?? ''
}

function emitState(next: FileFieldState): void {
  emit('update:modelValue', next)
}

function onFilesSelected(event: Event): void {
  const input = event.target as HTMLInputElement
  const selected = input.files ? Array.from(input.files) : []
  inputError.value = ''
  if (selected.length === 0) {
    return
  }
  const current = props.modelValue
  if (!multi.value) {
    emitState({ existing: current.existing, removed: [...current.existing], files: [selected[0]] })
    input.value = ''
    return
  }
  const occupied = kept.value.length + current.files.length
  const remaining = Math.max(0, maxSelect.value - occupied)
  if (remaining === 0) {
    inputError.value = `The maximum allowed files is ${maxSelect.value}. Remove one first.`
    input.value = ''
    return
  }
  if (selected.length > remaining) {
    inputError.value = `Only ${remaining} more file(s) can be added (maximum ${maxSelect.value}).`
  }
  const additions = selected.slice(0, remaining)
  emitState({ ...current, files: [...current.files, ...additions] })
  input.value = ''
}

function removeExisting(name: string): void {
  emitState({
    ...props.modelValue,
    removed: [...new Set([...props.modelValue.removed, name])],
  })
}

function restoreExisting(name: string): void {
  const restored = props.modelValue.removed.filter((item) => item !== name)
  if (!multi.value && props.modelValue.files.length > 0) {
    emitState({ ...props.modelValue, removed: restored, files: [] })
    return
  }
  emitState({ ...props.modelValue, removed: restored })
}

function removeNew(index: number): void {
  emitState({
    ...props.modelValue,
    files: props.modelValue.files.filter((_, position) => position !== index),
  })
}

function release(file: File): void {
  const url = previews.get(file)
  if (url) {
    URL.revokeObjectURL(url)
    previews.delete(file)
  }
}

watch(
  () => props.modelValue.files,
  (files) => {
    for (const file of Array.from(previews.keys())) {
      if (!files.includes(file)) {
        release(file)
      }
    }
    for (const file of files) {
      if (!isImageFilename(file.name) || previews.has(file)) {
        continue
      }
      if (typeof URL.createObjectURL === 'function') {
        previews.set(file, URL.createObjectURL(file))
      }
    }
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  for (const file of Array.from(previews.keys())) {
    release(file)
  }
})
</script>

<template>
  <div class="file-field">
    <div v-if="kept.length > 0 || removed.length > 0" class="file-list">
      <div v-for="name in kept" :key="name" class="file-item">
        <img
          v-if="canPreviewExisting(name)"
          class="file-thumb"
          :src="protectedURL(name)"
          :alt="name"
        />
        <div class="file-item-main">
          <span class="file-name">{{ name }}</span>
          <span v-if="field.protected && !fileToken" class="option-hint">
            Waiting for a file token to preview protected files.
          </span>
          <a
            v-if="canLinkExisting()"
            :href="protectedURL(name, true)"
            class="file-link"
          >
            Download
          </a>
        </div>
        <button
          type="button"
          class="btn-row danger"
          :aria-label="`Remove ${name}`"
          @click="removeExisting(name)"
        >
          Remove
        </button>
      </div>
      <div v-for="name in removed" :key="`removed-${name}`" class="file-item removed">
        <span class="file-name">{{ name }}</span>
        <span class="option-hint">Will be removed on save.</span>
        <button
          type="button"
          class="btn-row"
          :aria-label="`Restore ${name}`"
          @click="restoreExisting(name)"
        >
          Restore
        </button>
      </div>
    </div>

    <div v-if="modelValue.files.length > 0" class="file-list">
      <div v-for="(file, index) in modelValue.files" :key="`${file.name}-${index}`" class="file-item">
        <img
          v-if="previewFor(file)"
          class="file-thumb"
          :src="previewFor(file)"
          :alt="file.name"
        />
        <div class="file-item-main">
          <span class="file-name">{{ file.name }}</span>
          <span class="option-hint">{{ formatBytes(file.size) }} - will be uploaded</span>
        </div>
        <button
          type="button"
          class="btn-row danger"
          :aria-label="`Remove queued file ${file.name}`"
          @click="removeNew(index)"
        >
          Remove
        </button>
      </div>
    </div>

    <label class="file-picker btn-secondary" :for="inputId">
      {{ kept.length + modelValue.files.length === 0 ? 'Choose file' : multi ? 'Add files' : 'Replace file' }}
    </label>
    <input
      :id="inputId"
      ref="inputRef"
      class="sr-only"
      type="file"
      :accept="accept || undefined"
      :multiple="multi"
      @change="onFilesSelected"
    />
    <p v-if="maxSize > 0" class="option-hint">Maximum file size: {{ formatBytes(maxSize) }}.</p>
    <p v-if="mimeTypes.length > 0" class="option-hint">
      Allowed types: {{ mimeTypes.join(', ') }}.
    </p>
    <p v-if="inputError" class="field-error" role="alert">{{ inputError }}</p>
  </div>
</template>
