import assert from 'node:assert/strict'
import { mount } from '@vue/test-utils'
import { describe, it } from 'vitest'
import ColumnPicker from './ColumnPicker.vue'
import type { CollectionField } from '../lib/collections'

const fields: CollectionField[] = [
  { name: 'id', type: 'text', system: true },
  { name: 'title', type: 'text' },
  { name: 'created', type: 'date', system: true },
]

describe('ColumnPicker', () => {
  it('adds and removes columns while preserving field order', async () => {
    const wrapper = mount(ColumnPicker, {
      props: { fields, modelValue: ['id', 'title'] },
    })
    const created = wrapper
      .findAll('label')
      .find((label) => label.text().includes('created'))
    assert.ok(created)
    await created.get('input').setValue(true)
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [['id', 'title', 'created']])

    const title = wrapper
      .findAll('label')
      .find((label) => label.text().includes('title'))
    assert.ok(title)
    await title.get('input').setValue(false)
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[1], [['id']])
  })

  it('selects all fields on request', async () => {
    const wrapper = mount(ColumnPicker, {
      props: { fields, modelValue: ['id'] },
    })
    const reset = wrapper.findAll('button').find((button) => button.text() === 'Show all')
    assert.ok(reset)
    await reset.trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [['id', 'title', 'created']])
  })
})
