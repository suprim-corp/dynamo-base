import { RULE_KEYS, type CollectionRecord, type RuleKey } from './collections'

export type RulesMap = Record<RuleKey, string | null>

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
  return {
    listRule: null,
    viewRule: null,
    createRule: null,
    updateRule: null,
    deleteRule: null,
  }
}

export function rulesFromCollection(collection: CollectionRecord): RulesMap {
  const rules = emptyRules()
  for (const key of RULE_KEYS) {
    const value = collection[key]
    rules[key] = typeof value === 'string' ? value : null
  }
  return rules
}

export function rulesPayload(rules: RulesMap): Record<RuleKey, string | null> {
  const payload = {} as Record<RuleKey, string | null>
  for (const key of RULE_KEYS) {
    payload[key] = rules[key] === null ? null : String(rules[key])
  }
  return payload
}
