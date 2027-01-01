import assert from 'node:assert/strict'
import { mount } from '@vue/test-utils'
import { describe, it } from 'vitest'
import RecordToolbar from './RecordToolbar.vue'
import type { CollectionField } from '../lib/collections'

const fields: CollectionField[] = [
  { name: 'id', type: 'text', system: true },
  { name: 'title', type: 'text' },
  { name: 'views', type: 'number' },
  { name: 'published', type: 'bool' },
  { name: 'created', type: 'date', system: true },
]

describe('RecordToolbar', () => {
  it('emits selected column updates from the column picker', async () => {
    const wrapper = mount(RecordToolbar, {
      props: {
        search: '',
        filterInput: '',
        sort: '-created',
        perPage: 25,
        sortOptions: [{ value: '-created', label: 'Created' }],
        columns: fields,
        selectedColumns: ['id', 'title'],
      },
    })
    const created = wrapper
      .findAll('.column-picker-panel label')
      .find((label) => label.text().includes('created'))
    assert.ok(created)
    await created.get('input').setValue(true)
    const events = wrapper.emitted('update:selectedColumns')
    assert.ok(events)
    assert.deepEqual(events[0], [['id', 'title', 'created']])
  })

  it('builds filter conditions with numeric, text and boolean literals', async () => {
    const wrapper = mount(RecordToolbar, {
      props: {
        search: '',
        filterInput: 'status = "draft"',
        sort: '-created',
        perPage: 25,
        sortOptions: [{ value: '-created', label: 'Created' }],
        columns: fields,
        selectedColumns: ['id', 'title'],
      },
    })
    await wrapper.get('#filter-builder-field').setValue('views')
    await wrapper.get('#filter-builder-op').setValue('>')
    await wrapper.get('#filter-builder-value').setValue('10')
    await wrapper.findAll('button').find((button) => button.text() === 'Add condition')?.trigger('click')
    assert.deepEqual(wrapper.emitted('update:filterInput')?.[0], [
      '(status = "draft") && views > 10',
    ])

    await wrapper.setProps({ filterInput: '(status = "draft") && views > 10' })
    await wrapper.get('#filter-builder-field').setValue('title')
    await wrapper.get('#filter-builder-op').setValue('~')
    await wrapper.get('#filter-builder-value').setValue('hello "world"')
    await wrapper.findAll('button').find((button) => button.text() === 'Add condition')?.trigger('click')
    assert.deepEqual(wrapper.emitted('update:filterInput')?.[1], [
      '((status = "draft") && views > 10) && title ~ "hello \\"world\\""',
    ])
  })

  it('rejects invalid numeric and boolean filter builder values', async () => {
    const wrapper = mount(RecordToolbar, {
      props: {
        search: '',
        filterInput: '',
        sort: '-created',
        perPage: 25,
        sortOptions: [{ value: '-created', label: 'Created' }],
        columns: fields,
        selectedColumns: ['id', 'title'],
      },
    })
    await wrapper.get('#filter-builder-field').setValue('views')
    await wrapper.get('#filter-builder-value').setValue('abc')
    const add = wrapper.findAll('button').find((button) => button.text() === 'Add condition')
    assert.ok(add)
    await add.trigger('click')
    assert.equal(wrapper.emitted('update:filterInput'), undefined)
    assert.match(wrapper.text(), /Enter a decimal number without exponent notation\./)

    await wrapper.get('#filter-builder-value').setValue('1e-7')
    await add.trigger('click')
    assert.equal(wrapper.emitted('update:filterInput'), undefined)
    assert.match(wrapper.text(), /Enter a decimal number without exponent notation\./)

    await wrapper.get('#filter-builder-field').setValue('published')
    await add.trigger('click')
    assert.equal(wrapper.emitted('update:filterInput'), undefined)
    assert.match(wrapper.text(), /Choose true or false\./)

    await wrapper.get('#filter-builder-value').setValue('true')
    await add.trigger('click')
    assert.deepEqual(wrapper.emitted('update:filterInput')?.[0], ['published = true'])
  })
})
