<script setup lang="ts">
import type { RuleKey } from '../lib/collections'
import { RULE_META, type RuleMode, type RulesMap } from '../lib/collection_rules'

const rules = defineModel<RulesMap>({ required: true })

const props = defineProps<{
  errors?: Partial<Record<RuleKey, string>>
}>()

const MODES: Array<{ value: RuleMode; label: string }> = [
  { value: 'locked', label: 'Superusers only' },
  { value: 'expression', label: 'Filter expression' },
  { value: 'public', label: 'Public access' },
]

function setMode(key: RuleKey, mode: RuleMode): void {
  rules.value[key].mode = mode
}

function setExpression(key: RuleKey, event: Event): void {
  const target = event.target as HTMLTextAreaElement
  rules.value[key].expression = target.value
}
</script>

<template>
  <div class="rules-editor">
    <p class="hint">
      Locked rules allow only superusers. Filter expressions must be non-empty; choose Public
      access explicitly to allow guests and any authenticated user.
    </p>

    <div
      v-for="meta in RULE_META"
      :key="meta.key"
      class="rule-card"
      :class="{ invalid: Boolean(props.errors?.[meta.key]) }"
    >
      <h3 class="rule-name">{{ meta.label }} rule</h3>
      <p class="rule-description">{{ meta.description }}</p>

      <fieldset class="rule-modes">
        <legend class="sr-only">{{ meta.label }} rule access mode</legend>
        <label v-for="mode in MODES" :key="mode.value" class="rule-mode">
          <input
            :id="`rule-${meta.key}-${mode.value}`"
            type="radio"
            :name="`rule-${meta.key}`"
            :value="mode.value"
            :checked="rules[meta.key].mode === mode.value"
            @change="setMode(meta.key, mode.value)"
          />
          {{ mode.label }}
        </label>
      </fieldset>

      <p v-if="rules[meta.key].mode === 'locked'" class="rule-note">
        Only superusers can perform this action.
      </p>
      <template v-else-if="rules[meta.key].mode === 'expression'">
        <label class="rule-label" :for="`rule-${meta.key}`">Filter expression</label>
        <textarea
          :id="`rule-${meta.key}`"
          class="rule-input"
          rows="2"
          spellcheck="false"
          :value="rules[meta.key].expression"
          :placeholder="meta.placeholder"
          :aria-invalid="Boolean(props.errors?.[meta.key])"
          @input="setExpression(meta.key, $event)"
        ></textarea>
        <p class="rule-note">Enter a non-empty expression, for example @request.auth.id != "".</p>
      </template>
      <p v-else class="rule-public">
        Public access: guests and any authenticated user can perform this action.
      </p>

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

.rule-name {
  margin: 0;
  font-weight: 600;
  font-size: 14px;
}

.rule-description {
  margin: 2px 0 10px;
  color: var(--muted);
  font-size: 13px;
}

.rule-modes {
  border: 0;
  padding: 0;
  margin: 0 0 10px;
  display: flex;
  flex-wrap: wrap;
  gap: 8px 18px;
}

.rule-mode {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  cursor: pointer;
}

.rule-label {
  display: block;
  font-size: 13px;
  color: var(--muted);
  margin-bottom: 4px;
}

.rule-note {
  margin: 6px 0 0;
  color: var(--muted);
  font-size: 13px;
}

.rule-public {
  margin: 0;
  color: var(--danger);
  font-size: 13px;
  font-weight: 500;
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
