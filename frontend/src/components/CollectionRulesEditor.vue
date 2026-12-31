<script setup lang="ts">
import type { RuleKey } from '../lib/collections'
import { RULE_META, type RulesMap } from '../lib/collection_rules'

const rules = defineModel<RulesMap>({ required: true })

const props = defineProps<{
  errors?: Partial<Record<RuleKey, string>>
}>()

function isSuperuserOnly(key: RuleKey): boolean {
  return rules.value[key] === null
}

function setSuperuserOnly(key: RuleKey, event: Event): void {
  const target = event.target as HTMLInputElement
  rules.value[key] = target.checked ? null : ''
}

function setExpression(key: RuleKey, event: Event): void {
  const target = event.target as HTMLTextAreaElement
  rules.value[key] = target.value
}

function expression(key: RuleKey): string {
  const value = rules.value[key]
  return value === null ? '' : value
}
</script>

<template>
  <div class="rules-editor">
    <p class="hint">
      A locked rule allows only superusers. An unlocked rule with an empty expression allows
      public access; otherwise it is evaluated as a filter expression.
    </p>

    <div
      v-for="meta in RULE_META"
      :key="meta.key"
      class="rule-card"
      :class="{ invalid: Boolean(props.errors?.[meta.key]) }"
    >
      <div class="rule-head">
        <label class="rule-name" :for="`rule-${meta.key}`">{{ meta.label }} rule</label>
        <label class="lock-toggle">
          <input
            type="checkbox"
            :checked="isSuperuserOnly(meta.key)"
            :aria-label="`${meta.label} rule superuser only`"
            @change="setSuperuserOnly(meta.key, $event)"
          />
          Superuser only
        </label>
      </div>
      <p class="rule-description">{{ meta.description }}</p>

      <p v-if="isSuperuserOnly(meta.key)" class="rule-locked">
        Only superusers can perform this action.
      </p>
      <textarea
        v-else
        :id="`rule-${meta.key}`"
        class="rule-input"
        rows="2"
        spellcheck="false"
        :value="expression(meta.key)"
        :placeholder="meta.placeholder"
        :aria-invalid="Boolean(props.errors?.[meta.key])"
        @input="setExpression(meta.key, $event)"
      ></textarea>
      <p v-if="props.errors?.[meta.key]" class="field-error" role="alert">
        {{ props.errors[meta.key] }}
      </p>
    </div>
  </div>
</template>

<style scoped>
.rules-editor {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.rule-card {
  border: 1px solid var(--border);
  border-radius: 10px;
  padding: 14px 16px;
  background: var(--surface);
}

.rule-card.invalid {
  border-color: var(--danger);
}

.rule-head {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  flex-wrap: wrap;
}

.rule-name {
  font-weight: 600;
  font-size: 14px;
}

.rule-description {
  margin: 2px 0 10px;
  color: var(--muted);
  font-size: 13px;
}

.rule-locked {
  margin: 0;
  color: var(--muted);
  font-size: 13px;
}

.lock-toggle {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  color: var(--muted);
  cursor: pointer;
}

.rule-input {
  width: 100%;
  min-height: 60px;
  resize: vertical;
  padding: 8px 10px;
  border: 1px solid var(--border);
  border-radius: 8px;
  background: var(--bg);
  color: var(--text);
  font-family: var(--mono);
  font-size: 13px;
}

.rule-input:focus {
  border-color: var(--accent);
}

.rule-input[aria-invalid='true'] {
  border-color: var(--danger);
}
</style>
