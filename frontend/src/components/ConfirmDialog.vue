<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref, useId, watch } from 'vue'

const props = withDefaults(
  defineProps<{
    open: boolean
    title: string
    message: string
    confirmLabel?: string
    cancelLabel?: string
    busy?: boolean
  }>(),
  {
    confirmLabel: 'Confirm',
    cancelLabel: 'Cancel',
    busy: false,
  },
)

const emit = defineEmits<{
  confirm: []
  cancel: []
}>()

const titleId = useId()
const dialogRef = ref<HTMLElement | null>(null)
const cancelButton = ref<HTMLButtonElement | null>(null)
let previousFocus: HTMLElement | null = null

function cancel(): void {
  if (!props.busy) {
    emit('cancel')
  }
}

function restoreFocus(): void {
  const target = previousFocus
  previousFocus = null
  if (target && target.isConnected) {
    target.focus()
  }
}

function captureFocus(): void {
  const active = document.activeElement
  previousFocus = active instanceof HTMLElement && active !== document.body ? active : null
  void nextTick(() => {
    cancelButton.value?.focus()
  })
}

function focusableItems(): HTMLElement[] {
  if (!dialogRef.value) {
    return []
  }
  const selector =
    'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'
  return Array.from(dialogRef.value.querySelectorAll<HTMLElement>(selector))
}

function onKeydown(event: KeyboardEvent): void {
  if (!props.open) {
    return
  }
  if (event.key === 'Escape') {
    if (!props.busy) {
      event.preventDefault()
      emit('cancel')
    }
    return
  }
  if (event.key !== 'Tab') {
    return
  }
  const items = focusableItems()
  if (items.length === 0) {
    event.preventDefault()
    dialogRef.value?.focus()
    return
  }
  const first = items[0]
  const last = items[items.length - 1]
  const active = document.activeElement
  const inside = Boolean(
    dialogRef.value && active instanceof Node && dialogRef.value.contains(active),
  )
  if (event.shiftKey) {
    if (!inside || active === first) {
      event.preventDefault()
      last.focus()
    }
    return
  }
  if (!inside || active === last) {
    event.preventDefault()
    first.focus()
  }
}

watch(
  () => props.open,
  (open, wasOpen) => {
    if (open) {
      captureFocus()
    } else if (wasOpen) {
      restoreFocus()
    }
  },
)

onMounted(() => {
  document.addEventListener('keydown', onKeydown)
  if (props.open) {
    captureFocus()
  }
})

onBeforeUnmount(() => {
  document.removeEventListener('keydown', onKeydown)
  if (props.open) {
    restoreFocus()
  }
})
</script>

<template>
  <div v-if="open" class="dialog-backdrop" @click.self="cancel">
    <div
      ref="dialogRef"
      class="dialog"
      role="dialog"
      aria-modal="true"
      :aria-labelledby="titleId"
      tabindex="-1"
    >
      <h2 :id="titleId" class="dialog-title">{{ title }}</h2>
      <p class="dialog-message">{{ message }}</p>
      <div class="dialog-actions">
        <button
          ref="cancelButton"
          type="button"
          class="btn-secondary"
          :disabled="busy"
          @click="cancel"
        >
          {{ cancelLabel }}
        </button>
        <button type="button" class="btn-danger" :disabled="busy" @click="emit('confirm')">
          {{ busy ? 'Working…' : confirmLabel }}
        </button>
      </div>
    </div>
  </div>
</template>

<style scoped>
.dialog-backdrop {
  position: fixed;
  inset: 0;
  z-index: 100;
  display: grid;
  place-items: center;
  padding: 20px;
  background: rgb(8 15 24 / 55%);
}

.dialog {
  width: 100%;
  max-width: 440px;
  background: var(--surface);
  border: 1px solid var(--border);
  border-radius: 14px;
  box-shadow: var(--shadow);
  padding: 24px;
}

.dialog:focus {
  outline: none;
}

.dialog-title {
  margin: 0 0 8px;
  font-size: 19px;
  line-height: 1.3;
}

.dialog-message {
  margin: 0 0 20px;
  color: var(--muted);
  font-size: 14px;
  overflow-wrap: anywhere;
}

.dialog-actions {
  display: flex;
  justify-content: flex-end;
  gap: 10px;
  flex-wrap: wrap;
}

.btn-danger {
  border: 0;
  border-radius: 8px;
  padding: 8px 14px;
  background: var(--danger);
  color: #fff;
  font-weight: 600;
  cursor: pointer;
}

.btn-danger:disabled {
  opacity: 0.6;
  cursor: not-allowed;
}
</style>
