import { RULE_KEYS, type CollectionRecord, type RuleKey } from './collections'

export type RuleMode = 'locked' | 'expression' | 'public'

export interface RuleState {
  mode: RuleMode
  expression: string
}

export type RulesMap = Record<RuleKey, RuleState>

export interface RuleMeta {
  key: RuleKey
  label: string
  description: string
  placeholder: string
}

export const RULE_META: RuleMeta[] = [
  {
    key: 'listRule',
    label: 'List / search',
    description: 'Controls who can list and search records in this collection.',
    placeholder: '@request.auth.id != ""',
  },
  {
    key: 'viewRule',
    label: 'View',
    description: 'Controls who can view an individual record.',
    placeholder: 'id = @request.auth.id',
  },
  {
    key: 'createRule',
    label: 'Create',
    description: 'Controls who can create records.',
    placeholder: '@request.auth.id != ""',
  },
  {
    key: 'updateRule',
    label: 'Update',
    description: 'Controls who can update records.',
    placeholder: 'id = @request.auth.id',
  },
  {
    key: 'deleteRule',
    label: 'Delete',
    description: 'Controls who can delete records.',
    placeholder: 'id = @request.auth.id',
  },
]

export function emptyRules(): RulesMap {
  const rules = {} as RulesMap
  for (const key of RULE_KEYS) {
    rules[key] = { mode: 'locked', expression: '' }
  }
  return rules
}

export function rulesFromCollection(collection: CollectionRecord): RulesMap {
  const rules = emptyRules()
  for (const key of RULE_KEYS) {
    const value = collection[key]
    if (typeof value !== 'string') {
      rules[key] = { mode: 'locked', expression: '' }
    } else if (value === '') {
      rules[key] = { mode: 'public', expression: '' }
    } else {
      rules[key] = { mode: 'expression', expression: value }
    }
  }
  return rules
}

export function rulesPayload(rules: RulesMap): Record<RuleKey, string | null> {
  const payload = {} as Record<RuleKey, string | null>
  for (const key of RULE_KEYS) {
    const state = rules[key]
    if (state.mode === 'locked') {
      payload[key] = null
    } else if (state.mode === 'public') {
      payload[key] = ''
    } else {
      payload[key] = state.expression
    }
  }
  return payload
}

export function validateRules(rules: RulesMap): Partial<Record<RuleKey, string>> {
  const errors: Partial<Record<RuleKey, string>> = {}
  for (const key of RULE_KEYS) {
    const state = rules[key]
    if (state.mode === 'expression' && state.expression.trim() === '') {
      errors[key] = 'Enter a filter expression or choose Public access explicitly.'
    }
  }
  return errors
}
