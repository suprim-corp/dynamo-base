<script setup lang="ts">
import {
  fieldBool,
  fieldList,
  fieldNumber,
  fieldText,
  setFieldBool,
  setFieldList,
  setFieldNumber,
  setFieldText,
} from '../../lib/collection_field_input'
import type { EditableField } from '../../lib/collection_field_types'
import type { CollectionRecord } from '../../lib/collections'

const props = defineProps<{
  field: EditableField
  targets: CollectionRecord[]
}>()

function optionId(key: string): string {
  return `${props.field.clientKey}-${key}`
}
</script>

<template>
  <div class="field-options">
    <template v-if="field.type === 'select'">
      <label class="option-field" :for="optionId('values')">
        Options (one per line)
        <textarea
          :id="optionId('values')"
          rows="4"
          :value="fieldList(field, 'values')"
          placeholder="draft&#10;published"
          @input="setFieldList(field, 'values', $event)"
        ></textarea>
      </label>
      <div class="option-grid">
        <label class="option-field" :for="optionId('maxSelect')">
          Max select
          <input
            :id="optionId('maxSelect')"
            type="number"
            min="1"
            :value="fieldNumber(field, 'maxSelect', 1)"
            @input="setFieldNumber(field, 'maxSelect', $event)"
          />
        </label>
        <label class="option-field" :for="optionId('minSelect')">
          Min select
          <input
            :id="optionId('minSelect')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'minSelect')"
            @input="setFieldNumber(field, 'minSelect', $event)"
          />
        </label>
      </div>
    </template>

    <template v-if="field.type === 'file'">
      <div class="option-grid">
        <label class="option-field" :for="optionId('maxSelect')">
          Max files
          <input
            :id="optionId('maxSelect')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'maxSelect', 1)"
            @input="setFieldNumber(field, 'maxSelect', $event)"
          />
        </label>
        <label class="option-field" :for="optionId('maxSize')">
          Max file size (bytes)
          <input
            :id="optionId('maxSize')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'maxSize')"
            @input="setFieldNumber(field, 'maxSize', $event)"
          />
        </label>
      </div>
      <label class="option-field" :for="optionId('mimeTypes')">
        Allowed MIME types (one per line, empty allows all)
        <textarea
          :id="optionId('mimeTypes')"
          rows="3"
          :value="fieldList(field, 'mimeTypes')"
          placeholder="image/png&#10;application/pdf"
          @input="setFieldList(field, 'mimeTypes', $event)"
        ></textarea>
      </label>
      <label class="option-field" :for="optionId('thumbs')">
        Thumbnails (one per line)
        <textarea
          :id="optionId('thumbs')"
          rows="2"
          :value="fieldList(field, 'thumbs')"
          placeholder="100x100"
          @input="setFieldList(field, 'thumbs', $event)"
        ></textarea>
      </label>
      <div class="option-checks">
        <label class="option-check">
          <input
            type="checkbox"
            :checked="fieldBool(field, 'protected')"
            @change="setFieldBool(field, 'protected', $event)"
          />
          Protected files (require a file token)
        </label>
      </div>
    </template>

    <template v-if="field.type === 'relation'">
      <label class="option-field" :for="optionId('target')">
        Target collection
        <select
          :id="optionId('target')"
          :value="fieldText(field, 'collectionId')"
          @change="setFieldText(field, 'collectionId', $event)"
        >
          <option value="">Select a collection</option>
          <option v-for="target in targets" :key="target.id" :value="target.id">
            {{ target.name }} ({{ target.type }})
          </option>
        </select>
      </label>
      <div class="option-grid">
        <label class="option-field" :for="optionId('maxSelect')">
          Max select
          <input
            :id="optionId('maxSelect')"
            type="number"
            min="1"
            :value="fieldNumber(field, 'maxSelect', 1)"
            @input="setFieldNumber(field, 'maxSelect', $event)"
          />
        </label>
        <label class="option-field" :for="optionId('minSelect')">
          Min select
          <input
            :id="optionId('minSelect')"
            type="number"
            min="0"
            :value="fieldNumber(field, 'minSelect')"
            @input="setFieldNumber(field, 'minSelect', $event)"
          />
        </label>
      </div>
      <label class="option-field" :for="optionId('displayFields')">
        Display fields (one per line, optional)
        <textarea
          :id="optionId('displayFields')"
          rows="2"
          :value="fieldList(field, 'displayFields')"
          @input="setFieldList(field, 'displayFields', $event)"
        ></textarea>
      </label>
      <div class="option-checks">
        <label class="option-check">
          <input
            type="checkbox"
            :checked="fieldBool(field, 'cascadeDelete')"
            @change="setFieldBool(field, 'cascadeDelete', $event)"
          />
          Cascade delete related records
        </label>
      </div>
    </template>
  </div>
</template>
