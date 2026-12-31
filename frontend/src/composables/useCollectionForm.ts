import { computed, reactive, ref, watch } from 'vue'
import { applyCollectionSaveError } from '../lib/collection_errors'
import { toFieldPayload } from '../lib/collection_fields'
import {
  buildCreatePayload,
  buildUpdatePayload,
  collectionToForm,
  duplicateCollectionForm,
  newCollectionForm,
  originalFieldInfo,
  validateCollectionForm,
  type CollectionFormState,
  type OriginalFieldInfo,
  type SaveResult,
} from '../lib/collection_form'
import { rulesPayload } from '../lib/collection_rules'
import {
  collectionErrorMessage,
  createCollection,
  getCollection,
  listCollections,
  updateCollection,
  type CollectionRecord,
  type RuleKey,
} from '../lib/collections'

export function useCollectionForm() {
  const form = reactive<CollectionFormState>(newCollectionForm())
  const collections = ref<CollectionRecord[]>([])
  const exists = ref(false)
  const isSystem = ref(false)
  const currentId = ref('')
  const originalName = ref('')
  const originalFields = ref<OriginalFieldInfo[]>([])

  const loading = ref(false)
  const saving = ref(false)
  const loadError = ref('')
  const saveError = ref('')
  const savedMessage = ref('')
  const nameError = ref('')
  const typeError = ref('')
  const fieldsError = ref('')
  const fieldErrorsMap = ref<Record<string, string>>({})
  const ruleErrors = ref<Partial<Record<RuleKey, string>>>({})

  const baseline = ref('')
  const hasBaseline = ref(false)
  let loadSequence = 0

  function snapshot(): string {
    return JSON.stringify({
      name: form.name,
      type: form.type,
      fields: form.fields.map(toFieldPayload),
      rules: rulesPayload(form.rules),
    })
  }

  const isDirty = computed(() => hasBaseline.value && snapshot() !== baseline.value)

  watch(isDirty, (dirty) => {
    if (dirty) {
      savedMessage.value = ''
    }
  })

  function clearErrors(): void {
    loadError.value = ''
    saveError.value = ''
    nameError.value = ''
    typeError.value = ''
    fieldsError.value = ''
    fieldErrorsMap.value = {}
    ruleErrors.value = {}
  }

  function finishLoad(): void {
    baseline.value = snapshot()
    hasBaseline.value = true
    loading.value = false
  }

  function applyExisting(collection: CollectionRecord): void {
    const next = collectionToForm(collection)
    form.name = next.name
    form.type = next.type
    form.fields = next.fields
    form.rules = next.rules
    exists.value = true
    isSystem.value = Boolean(collection.system)
    currentId.value = String(collection.id ?? '')
    originalName.value = form.name
    originalFields.value = originalFieldInfo(form.fields)
  }

  function beginLoad(): number {
    const sequence = ++loadSequence
    loading.value = true
    hasBaseline.value = false
    savedMessage.value = ''
    clearErrors()
    return sequence
  }

  async function loadNew(duplicateOf?: string): Promise<void> {
    const sequence = beginLoad()
    exists.value = false
    isSystem.value = false
    currentId.value = ''
    originalName.value = ''
    originalFields.value = []
    try {
      const listPromise = listCollections()
      if (duplicateOf) {
        const [list, source] = await Promise.all([listPromise, getCollection(duplicateOf)])
        if (sequence !== loadSequence) {
          return
        }
        collections.value = list
        const next = duplicateCollectionForm(source)
        form.name = next.name
        form.type = next.type
        form.fields = next.fields
        form.rules = next.rules
      } else {
        const list = await listPromise
        if (sequence !== loadSequence) {
          return
        }
        collections.value = list
        const next = newCollectionForm()
        form.name = next.name
        form.type = next.type
        form.fields = next.fields
        form.rules = next.rules
      }
      finishLoad()
    } catch (error) {
      if (sequence !== loadSequence) {
        return
      }
      loadError.value = collectionErrorMessage(error, 'Failed to load collection editor.')
      loading.value = false
    }
  }

  async function loadExisting(idOrName: string): Promise<void> {
    const sequence = beginLoad()
    try {
      const [list, collection] = await Promise.all([
        listCollections(),
        getCollection(idOrName),
      ])
      if (sequence !== loadSequence) {
        return
      }
      collections.value = list
      applyExisting(collection)
      finishLoad()
    } catch (error) {
      if (sequence !== loadSequence) {
        return
      }
      loadError.value = collectionErrorMessage(error, 'Failed to load collection.')
      loading.value = false
    }
  }

  function validate(): boolean {
    clearErrors()
    savedMessage.value = ''
    const validation = validateCollectionForm(form, {
      exists: exists.value,
      isSystem: isSystem.value,
      originalName: originalName.value,
    })
    nameError.value = validation.nameError
    typeError.value = validation.typeError
    fieldErrorsMap.value = validation.fieldErrors
    ruleErrors.value = validation.ruleErrors
    return (
      validation.nameError === '' &&
      validation.typeError === '' &&
      Object.keys(validation.fieldErrors).length === 0 &&
      Object.keys(validation.ruleErrors).length === 0
    )
  }

  async function save(): Promise<SaveResult | null> {
    if (saving.value || !validate()) {
      return null
    }
    saving.value = true
    try {
      if (exists.value) {
        const updated = await updateCollection(
          currentId.value || originalName.value,
          buildUpdatePayload(form),
        )
        applyExisting(updated)
        baseline.value = snapshot()
        hasBaseline.value = true
        savedMessage.value = 'Changes saved.'
        return { id: currentId.value, created: false }
      }
      const created = await createCollection(buildCreatePayload(form))
      applyExisting(created)
      baseline.value = snapshot()
      hasBaseline.value = true
      savedMessage.value = 'Collection created.'
      return { id: currentId.value, created: true }
    } catch (error) {
      applyCollectionSaveError(error, {
        saveError,
        nameError,
        typeError,
        fieldsError,
        ruleErrors,
      })
      return null
    } finally {
      saving.value = false
    }
  }

  return {
    form,
    collections,
    exists,
    isSystem,
    currentId,
    originalFields,
    loading,
    saving,
    loadError,
    saveError,
    savedMessage,
    nameError,
    typeError,
    fieldsError,
    fieldErrorsMap,
    ruleErrors,
    isDirty,
    loadNew,
    loadExisting,
    validate,
    save,
  }
}
