<script setup lang="ts">
import {
  fieldBool,
  fieldNumber,
  fieldText,
  setFieldBool,
  setFieldNumber,
  setFieldText,
} from '../../lib/collection_field_input'
import type { EditableField } from '../../lib/collection_field_types'

const props = defineProps<{
  field: EditableField
}>()

function optionId(key: string): string {
  return `${props.field.clientKey}-${key}`
}
</script>

<template>
  <div class="field-options">
    <template v-if="['text', 'editor', 'email', 'url'].includes(field.type)">
      <div class="option-grid">
        <label class="option-field" :for="optionId('min')">
          Min length
          <input
            :id="optionId('min')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'min')"
            @input="setFieldNumber(field, 'min', $event)"
          />
        </label>
        <label class="option-field" :for="optionId('max')">
          Max length
          <input
            :id="optionId('max')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'max')"
            @input="setFieldNumber(field, 'max', $event)"
          />
        </label>
      </div>
      <template v-if="field.type === 'text'">
        <label class="option-field" :for="optionId('pattern')">
          Validation pattern (regex)
          <input
            :id="optionId('pattern')"
            type="text"
            :value="fieldText(field, 'pattern')"
            placeholder="^[a-z0-9]+$"
            spellcheck="false"
            @input="setFieldText(field, 'pattern', $event)"
          />
        </label>
        <label class="option-field" :for="optionId('autogenerate')">
          Autogenerate pattern
          <input
            :id="optionId('autogenerate')"
            type="text"
            :value="fieldText(field, 'autogeneratePattern')"
            placeholder="[a-z0-9]{15}"
            spellcheck="false"
            @input="setFieldText(field, 'autogeneratePattern', $event)"
          />
        </label>
      </template>
    </template>

    <div v-if="field.type === 'number'" class="option-grid">
      <label class="option-field" :for="optionId('min')">
        Min value
        <input
          :id="optionId('min')"
          type="number"
          :value="fieldNumber(field, 'min')"
          @input="setFieldNumber(field, 'min', $event)"
        />
      </label>
      <label class="option-field" :for="optionId('max')">
        Max value
        <input
          :id="optionId('max')"
          type="number"
          :value="fieldNumber(field, 'max')"
          @input="setFieldNumber(field, 'max', $event)"
        />
      </label>
    </div>

    <div v-if="field.type === 'autodate'" class="option-checks">
      <label class="option-check">
        <input
          type="checkbox"
          :checked="fieldBool(field, 'onCreate')"
          @change="setFieldBool(field, 'onCreate', $event)"
        />
        Set on create
      </label>
      <label class="option-check">
        <input
          type="checkbox"
          :checked="fieldBool(field, 'onUpdate')"
          @change="setFieldBool(field, 'onUpdate', $event)"
        />
        Set on update
      </label>
    </div>

    <div v-if="field.type === 'password'" class="option-grid">
      <label class="option-field" :for="optionId('min')">
        Min length
        <input
          :id="optionId('min')"
          type="number"
          min="0"
          :value="fieldNumber(field, 'min')"
          @input="setFieldNumber(field, 'min', $event)"
        />
      </label>
      <label class="option-field" :for="optionId('max')">
        Max length
        <input
          :id="optionId('max')"
          type="number"
          min="0"
          :value="fieldNumber(field, 'max')"
          @input="setFieldNumber(field, 'max', $event)"
        />
      </label>
      <label class="option-field" :for="optionId('cost')">
        Bcrypt cost (0 = server default)
        <input
          :id="optionId('cost')"
          type="number"
          min="0"
          :value="fieldNumber(field, 'cost')"
          @input="setFieldNumber(field, 'cost', $event)"
        />
      </label>
    </div>

    <p
      v-if="field.type === 'bool' || field.type === 'date' || field.type === 'json'"
      class="option-hint"
    >
      No additional options are required for this field type.
    </p>
  </div>
</template>
