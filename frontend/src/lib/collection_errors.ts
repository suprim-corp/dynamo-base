import type { Ref } from 'vue'
import { ApiError, fieldErrors } from './api'
import { collectionErrorMessage, RULE_KEYS, type RuleKey } from './collections'

export interface CollectionErrorSink {
  saveError: Ref<string>
  nameError: Ref<string>
  typeError: Ref<string>
  fieldsError: Ref<string>
  ruleErrors: Ref<Partial<Record<RuleKey, string>>>
}

const KNOWN_KEYS = ['name', 'type', 'fields', ...RULE_KEYS]

export function applyCollectionSaveError(error: unknown, sink: CollectionErrorSink): void {
  if (!(error instanceof ApiError)) {
    sink.saveError.value = collectionErrorMessage(error, 'Failed to save collection.')
    return
  }
  const fields = fieldErrors(error)
  let mapped = false
  let unknown = false

  if (fields.name) {
    sink.nameError.value = fields.name
    mapped = true
  }
  if (fields.type) {
    sink.typeError.value = fields.type
    mapped = true
  }
  if (fields.fields) {
    sink.fieldsError.value = fields.fields
    mapped = true
  }
  const ruleMap: Partial<Record<RuleKey, string>> = {}
  for (const key of RULE_KEYS) {
    if (fields[key]) {
      ruleMap[key] = fields[key]
      mapped = true
    }
  }
  sink.ruleErrors.value = ruleMap

  for (const key of Object.keys(fields)) {
    if (!KNOWN_KEYS.includes(key)) {
      unknown = true
    }
  }
  if (unknown || (!mapped && Object.keys(fields).length === 0)) {
    sink.saveError.value = error.message
  }
}
