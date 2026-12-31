import { computed, ref } from 'vue'
import { fieldErrors } from '../lib/api'
import { getCollection, type CollectionField, type CollectionRecord } from '../lib/collections'
import { recordFormSnapshot, recordToForm, type RecordFormValues } from '../lib/record_form'
import { buildRecordSubmission } from '../lib/record_form_payload'
import {
  formFields,
  hasProtectedFileValues,
  relationExpandFields,
} from '../lib/record_values'
import {
  createRecord,
  deleteRecord,
  getRecord,
  recordErrorMessage,
  requestFileToken,
  updateRecord,
  type RecordItem,
  type RecordSubmission,
} from '../lib/records'

export interface RecordSaveResult {
  id: string
  created: boolean
}

interface LoadOptions {
  silent?: boolean
}

type RecordLoadResult = 'applied' | 'stale' | 'failed'

export function useRecordEditor() {
  const collection = ref<CollectionRecord | null>(null)
  const record = ref<RecordItem | null>(null)
  const recordId = ref('')
  const values = ref<RecordFormValues>({})
  const loading = ref(false)
  const loadError = ref('')
  const saving = ref(false)
  const deleting = ref(false)
  const saveError = ref('')
  const savedMessage = ref('')
  const fieldErrorsMap = ref<Record<string, string>>({})
  const fileToken = ref('')
  const fileTokenError = ref('')
  const baseline = ref('')
  const hasBaseline = ref(false)
  let currentKey = ''
  let sequence = 0

  const fields = computed<CollectionField[]>(() =>
    collection.value ? formFields(collection.value) : [],
  )
  const exists = computed(() => recordId.value !== '')
  const snapshot = computed(() =>
    collection.value ? recordFormSnapshot(collection.value, values.value) : '',
  )
  const isDirty = computed(() => hasBaseline.value && snapshot.value !== baseline.value)

  function finishBaseline(): void {
    baseline.value = snapshot.value
    hasBaseline.value = true
  }
  function markClean(): void {
    finishBaseline()
  }
  function clearErrors(): void {
    loadError.value = ''
    saveError.value = ''
    fieldErrorsMap.value = {}
    savedMessage.value = ''
  }
  function setFieldValue(name: string, value: RecordFormValues[string]): void {
    values.value[name] = value
    if (fieldErrorsMap.value[name]) {
      const next = { ...fieldErrorsMap.value }
      delete next[name]
      fieldErrorsMap.value = next
    }
  }
  async function loadFileToken(
    loaded: CollectionRecord,
    rec: RecordItem | null,
    seq: number,
  ): Promise<void> {
    fileToken.value = ''
    fileTokenError.value = ''
    const list = Array.isArray(loaded.fields) ? loaded.fields : []
    if (!hasProtectedFileValues(list, rec)) {
      return
    }
    try {
      const token = await requestFileToken()
      if (seq === sequence) {
        fileToken.value = token
      }
    } catch (error) {
      if (seq === sequence) {
        fileTokenError.value = recordErrorMessage(
          error,
          'Failed to obtain a token for protected file previews.',
        )
      }
    }
  }
  async function load(collectionKey: string, id: string, options: LoadOptions = {}): Promise<RecordLoadResult> {
    const seq = ++sequence
    const startSnapshot = snapshot.value
    const startBaseline = baseline.value
    const startRecordId = recordId.value
    const startCollectionId = collection.value?.id ?? ''
    currentKey = collectionKey
    if (!options.silent) {
      loading.value = true
      clearErrors()
      hasBaseline.value = false
    }
    try {
      const loaded = await getCollection(collectionKey)
      const expand = relationExpandFields(loaded.fields ?? [])
        .join(',')
      const rec = id !== '' ? await getRecord(loaded.id, id, { expand: expand || undefined }) : null
      if (seq !== sequence) {
        return 'stale'
      }
      if (
        options.silent &&
        (saving.value ||
          snapshot.value !== startSnapshot ||
          baseline.value !== startBaseline ||
          recordId.value !== startRecordId ||
          (collection.value?.id ?? '') !== startCollectionId)
      ) {
        return 'stale'
      }
      collection.value = loaded
      record.value = rec
      recordId.value = rec?.id ?? ''
      values.value = recordToForm(loaded, rec)
      finishBaseline()
      await loadFileToken(loaded, rec, seq)
      return 'applied'
    } catch (error) {
      if (seq !== sequence) {
        return 'stale'
      }
      if (!options.silent) {
        collection.value = null
        record.value = null
        recordId.value = ''
        loadError.value = recordErrorMessage(error, 'Failed to load record.')
      }
      return 'failed'
    } finally {
      if (seq === sequence && !options.silent) {
        loading.value = false
      }
    }
  }
  async function submit(
    submission: RecordSubmission,
    creating: boolean,
  ): Promise<RecordSaveResult | null> {
    const active = collection.value
    if (!active) {
      return null
    }
    const expand = relationExpandFields(active.fields ?? [])
      .join(',')
    if (creating) {
      const created = await createRecord(active.id, submission, expand || undefined)
      record.value = created
      recordId.value = created.id
      values.value = recordToForm(active, created)
      finishBaseline()
      await loadFileToken(active, created, sequence)
      savedMessage.value = 'Record created.'
      return { id: created.id, created: true }
    }
    const updated = await updateRecord(active.id, recordId.value, submission, expand || undefined)
    record.value = updated
    values.value = recordToForm(active, updated)
    finishBaseline()
    await loadFileToken(active, updated, sequence)
    savedMessage.value = 'Changes saved.'
    return { id: updated.id, created: false }
  }
  async function save(): Promise<RecordSaveResult | null> {
    const active = collection.value
    if (!active || saving.value) {
      return null
    }
    clearErrors()
    const creating = !exists.value
    const built = buildRecordSubmission(active, values.value, { creating })
    fieldErrorsMap.value = { ...built.errors }
    if (Object.keys(built.errors).length > 0 || !built.submission) {
      saveError.value = 'Please fix the validation errors below.'
      return null
    }
    sequence += 1
    saving.value = true
    try {
      return await submit(built.submission, creating)
    } catch (error) {
      fieldErrorsMap.value = fieldErrors(error)
      saveError.value = recordErrorMessage(error, 'Failed to save record.')
      return null
    } finally {
      saving.value = false
    }
  }
  async function remove(): Promise<boolean> {
    const active = collection.value
    if (!active || !recordId.value || deleting.value) {
      return false
    }
    sequence += 1
    deleting.value = true
    saveError.value = ''
    try {
      await deleteRecord(active.id, recordId.value)
      record.value = null
      recordId.value = ''
      finishBaseline()
      return true
    } catch (error) {
      saveError.value = recordErrorMessage(error, 'Failed to delete record.')
      return false
    } finally {
      deleting.value = false
    }
  }
  function reloadCurrent(silent = true): Promise<RecordLoadResult> {
    if (currentKey === '' || recordId.value === '') {
      return Promise.resolve('stale')
    }
    return load(currentKey, recordId.value, { silent })
  }

  return {
    collection, record, recordId, values, fields, exists, loading, loadError,
    saving, deleting, saveError, savedMessage, fieldErrorsMap, fileToken,
    fileTokenError, isDirty, setFieldValue, markClean, load, reloadCurrent,
    save, remove,
  }
}
