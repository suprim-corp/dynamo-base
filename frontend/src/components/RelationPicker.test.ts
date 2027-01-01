import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import RelationPicker from './RelationPicker.vue'
import type { CollectionField, CollectionRecord } from '../lib/collections'
import { jsonResponse, mockFetch } from '../test_utils'

const target: CollectionRecord = {
  id: 'col_authors',
  name: 'authors',
  type: 'base',
  fields: [
    { name: 'id', type: 'text', system: true },
    { name: 'name', type: 'text' },
  ],
}

const authors = [
  { id: 'author1', name: 'Ada Lovelace' },
  { id: 'author2', name: 'Grace Hopper' },
  { id: 'author3', name: 'Linus Torvalds' },
]

function relationField(overrides: Partial<CollectionField> = {}): CollectionField {
  return {
    name: 'author',
    type: 'relation',
    collectionId: 'col_authors',
    maxSelect: 1,
    displayFields: ['name'],
    ...overrides,
  }
}

function mockAuthors() {
  return mockFetch((url) => {
    if (url === '/api/collections/col_authors') {
      return jsonResponse(200, target)
    }
    if (url.startsWith('/api/collections/col_authors/records?')) {
      return jsonResponse(200, {
        page: 1,
        perPage: 20,
        totalItems: 3,
        totalPages: 1,
        items: authors,
      })
    }
    if (url.startsWith('/api/collections/col_authors/records/')) {
      const id = url.split('/').pop() ?? ''
      const record = authors.find((item) => item.id === id)
      return record ? jsonResponse(200, record) : jsonResponse(404, { status: 404, message: 'Not found', data: {} })
    }
    return undefined
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RelationPicker', () => {
  it('searches target records, selects one and clears the input', async () => {
    const fetchMock = mockAuthors()
    const wrapper = mount(RelationPicker, {
      props: { field: relationField(), modelValue: '' },
    })
    const input = wrapper.get('input[type="search"]')
    await input.trigger('focus')
    await flushPromises()
    assert.match(wrapper.text(), /Ada Lovelace/)
    assert.match(wrapper.text(), /Grace Hopper/)

    const searchCall = fetchMock.mock.calls.find((call) =>
      String(call[0]).includes('/api/collections/col_authors/records?'),
    )
    assert.ok(searchCall)
    assert.match(String(searchCall[0]), /sort=-created/)
    assert.match(String(searchCall[0]), /skipTotal=true/)

    await input.setValue('grace')
    await flushPromises()
    const filteredCall = fetchMock.mock.calls.at(-1)
    assert.ok(filteredCall)
    const query = new URL(String(filteredCall[0]), 'http://localhost')
      .searchParams
    const filter = query.get('filter') ?? ''
    assert.match(filter, /name ~ "grace"/)
    assert.match(filter, /id ~ "grace"/)
    assert.doesNotMatch(filter, /id ~ "grace" \|\| id ~ "grace"/)

    const choices = wrapper.findAll('.relation-result')
    assert.ok(choices.length > 0)
    await choices[0].trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], ['author1'])
  })

  it('shows expanded labels for selected records and removes the selection', async () => {
    mockAuthors()
    const wrapper = mount(RelationPicker, {
      props: {
        field: relationField(),
        modelValue: 'author1',
        expanded: { id: 'author1', name: 'Ada Lovelace' },
      },
    })
    await flushPromises()
    assert.match(wrapper.text(), /Ada Lovelace/)
    assert.match(wrapper.text(), /author1/)
    const remove = wrapper.get('button[aria-label="Remove Ada Lovelace"]')
    await remove.trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [''])
  })

  it('loads selected records that were not included in expand data', async () => {
    const fetchMock = mockAuthors()
    mount(RelationPicker, {
      props: { field: relationField(), modelValue: 'author2' },
    })
    await flushPromises()
    assert.ok(
      fetchMock.mock.calls.some((call) =>
        String(call[0]).endsWith('/api/collections/col_authors/records/author2'),
      ),
    )
  })

  it('supports multi-relations and stops at maxSelect', async () => {
    const fetchMock = mockAuthors()
    const wrapper = mount(RelationPicker, {
      props: {
        field: relationField({ maxSelect: 2 }),
        modelValue: ['author1'],
        expanded: [{ id: 'author1', name: 'Ada Lovelace' }],
      },
    })
    await wrapper.get('input[type="search"]').trigger('focus')
    await flushPromises()
    const matches = wrapper.findAll('.relation-result')
    assert.equal(matches.length, 2, 'already selected records are hidden from results')
    await matches[0].trigger('click')
    assert.deepEqual(wrapper.emitted('update:modelValue')?.[0], [['author1', 'author2']])

    await wrapper.setProps({ modelValue: ['author1', 'author2'] })
    assert.equal(
      (wrapper.get('input[type="search"]').element as HTMLInputElement).disabled,
      true,
    )
    assert.match(wrapper.text(), /Maximum of 2 related records selected/)
    assert.ok(fetchMock.mock.calls.length > 0)
  })

  it('shows an error when the search request fails', async () => {
    mockFetch((url) => {
      if (url === '/api/collections/col_authors') {
        return jsonResponse(200, target)
      }
      if (url.startsWith('/api/collections/col_authors/records?')) {
        return jsonResponse(500, { status: 500, message: 'Search failed.', data: {} })
      }
      return undefined
    })
    const wrapper = mount(RelationPicker, {
      props: { field: relationField(), modelValue: '' },
    })
    await wrapper.get('input[type="search"]').trigger('focus')
    await flushPromises()
    assert.match(wrapper.text(), /Search failed\./)
  })
})
