import { computed, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { onBeforeRouteLeave, onBeforeRouteUpdate, useRoute, useRouter } from 'vue-router'
import { fetchAppName } from '../lib/app_brand'
import { connectRealtime, type RealtimeConnection, type RealtimeChange } from '../lib/realtime'
import { useRecordEditor } from './useRecordEditor'

export function useRecordEditorPage() {
  const route = useRoute()
  const router = useRouter()
  const editor = useRecordEditor()
  const {
    collection, record, recordId, values, fields, exists, loading, loadError,
    saving, deleting, saveError, savedMessage, fieldErrorsMap, fileToken,
    fileTokenError, isDirty, setFieldValue, markClean, load, reloadCurrent,
    save, remove,
  } = editor
  const appName = ref('DynamoBase')
  const pendingDelete = ref(false)
  const remoteNotice = ref('')
  const remoteDeleted = ref(false)
  let connection: RealtimeConnection | null = null

  const collectionKey = computed(() =>
    typeof route.params.collection === 'string' ? route.params.collection : '',
  )
  const recordParam = computed(() =>
    typeof route.params.id === 'string' ? route.params.id : '',
  )

  function stopRealtime(): void {
    if (connection) {
      connection.close()
      connection = null
    }
  }

  function startRealtime(): void {
    stopRealtime()
    if (!collection.value || !recordId.value) {
      return
    }
    const topic = `${collection.value.id}/${recordId.value}`
    try {
      connection = connectRealtime({
        topic,
        onEvent: (change) => {
          void handleRemoteChange(change)
        },
        onStatus: () => undefined,
      })
    } catch {
      connection = null
    }
  }

  async function handleRemoteChange(change: RealtimeChange): Promise<void> {
    if (change.action === 'delete') {
      remoteDeleted.value = true
      remoteNotice.value = 'This record was deleted in another session.'
      return
    }
    if (isDirty.value || saving.value) {
      remoteNotice.value =
        'This record was updated in another session. Your unsaved edits were kept.'
      return
    }
    remoteNotice.value = ''
    const result = await reloadCurrent(true)
    if (result === 'applied') {
      return
    }
    if (result === 'failed') {
      remoteNotice.value =
        'This record was updated in another session and could not be reloaded automatically. Your edits were kept.'
      return
    }
    if (isDirty.value) {
      remoteNotice.value =
        'This record was updated in another session. Your unsaved edits were kept.'
    }
  }

  async function reloadFromServer(): Promise<void> {
    remoteDeleted.value = false
    const result = await reloadCurrent(true)
    if (result === 'applied') {
      remoteNotice.value = ''
      return
    }
    remoteNotice.value =
      result === 'stale'
        ? 'Your edits changed while reloading. Try again.'
        : 'Could not reload the record. Try again.'
  }

  async function syncRoute(): Promise<void> {
    const key = collectionKey.value.trim()
    const id = recordParam.value
    remoteNotice.value = ''
    remoteDeleted.value = false
    const alreadyLoaded =
      id !== '' &&
      recordId.value === id &&
      collection.value !== null &&
      (collection.value.id === key || collection.value.name === key)
    if (alreadyLoaded) {
      startRealtime()
      return
    }
    stopRealtime()
    await load(key, id)
    if (collectionKey.value.trim() === key && recordParam.value === id) {
      startRealtime()
    }
  }

  async function saveRecord(): Promise<void> {
    const result = await save()
    if (result && result.created) {
      await router.replace({
        name: 'record-edit',
        params: { collection: collectionKey.value, id: result.id },
      })
    }
  }

  async function confirmDelete(): Promise<void> {
    if (deleting.value) {
      return
    }
    const deleted = await remove()
    pendingDelete.value = false
    if (!deleted) {
      return
    }
    markClean()
    stopRealtime()
    await router.push({ name: 'records', params: { collection: collectionKey.value } })
  }

  function cancelDelete(): void {
    if (!deleting.value) {
      pendingDelete.value = false
    }
  }

  function promptLeave(): boolean {
    return window.confirm('You have unsaved changes. Discard them and leave this page?')
  }

  function handleBeforeUnload(event: BeforeUnloadEvent): void {
    if (!isDirty.value) {
      return
    }
    event.preventDefault()
    event.returnValue = ''
  }

  onBeforeRouteLeave(() => !isDirty.value || promptLeave())
  onBeforeRouteUpdate((to, from) => {
    if (to.params.id === from.params.id && to.params.collection === from.params.collection) {
      return true
    }
    return !isDirty.value || promptLeave()
  })

  watch([collectionKey, recordParam], () => {
    void syncRoute()
  }, { immediate: true })

  onMounted(() => {
    window.addEventListener('beforeunload', handleBeforeUnload)
    void fetchAppName()
      .then((name) => {
        appName.value = name
      })
  })

  onBeforeUnmount(() => {
    window.removeEventListener('beforeunload', handleBeforeUnload)
    stopRealtime()
  })

  return {
    appName, collection, record, recordId, values, fields, exists,
    loading, loadError, saving, deleting, saveError, savedMessage,
    fieldErrorsMap, fileToken, fileTokenError, pendingDelete,
    remoteNotice, remoteDeleted, collectionKey, setFieldValue,
    saveRecord, confirmDelete, cancelDelete, reloadFromServer,
  }
}
