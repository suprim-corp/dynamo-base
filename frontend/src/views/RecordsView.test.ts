import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import {
  createRecordsState,
  listRequests,
  mountRecordsView,
  recordsApi,
  sampleRecords,
  type RecordsApiState,
} from './records_test_utils'
import type { RecordItem } from '../lib/records'
import { FakeEventSource } from '../test_utils'

function manyRecords(count: number): RecordItem[] {
  return Array.from({ length: count }, (_, index) => ({
    id: `rec-${index + 1}`,
    title: `Post ${index + 1}`,
    status: index % 2 === 0 ? 'draft' : 'published',
    author: '',
    photo: '',
  }))
}

function lastListUrl(state: RecordsApiState): URL {
  const requests = listRequests(state)
  const url = requests.at(-1)
  assert.ok(url, 'expected a record list request')
  return url
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
})

describe('RecordsView list', () => {
  it('renders collection metadata, columns, formatted cells and total count', async () => {
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const text = wrapper.text()
    assert.match(text, /posts/)
    assert.match(text, /3 record\(s\)/)
    assert.match(text, /First post/)
    assert.match(text, /Ada Lovelace/)
    const headers = wrapper.findAll('thead th').map((cell) => cell.text())
    assert.deepEqual(headers, [
      'Select all records on this page',
      'ID',
      'title',
      'status',
      'author',
      'photo',
      'Actions',
    ])
    assert.equal(wrapper.findAll('tbody tr').length, 3)
    const firstRow = wrapper.findAll('tbody tr')[0]
    assert.match(firstRow.text(), /rec1/)
    assert.match(firstRow.text(), /First post/)
    assert.match(firstRow.text(), /Draft|draft/)
    assert.match(firstRow.text(), /Ada Lovelace/)
    const firstRequest = listRequests(state)[0]
    assert.equal(firstRequest.searchParams.get('sort'), '-created')
    assert.equal(firstRequest.searchParams.get('expand'), 'author')
    assert.equal(firstRequest.searchParams.get('cursor'), '')
  })

  it('walks cursor pages forwards and backwards', async () => {
    const state = createRecordsState({ items: manyRecords(30) })
    const { wrapper } = await mountRecordsView(recordsApi(state))
    assert.equal(wrapper.findAll('tbody tr').length, 25)
    assert.match(wrapper.text(), /30 record\(s\)/)
    assert.match(wrapper.text(), /Page 1/)
    const next = wrapper.findAll('button').find((button) => button.text() === 'Next')
    assert.ok(next)
    assert.equal((next.element as HTMLButtonElement).disabled, false)

    await next.trigger('click')
    await flushPromises()
    assert.equal(wrapper.findAll('tbody tr').length, 5)
    assert.match(wrapper.text(), /Page 2/)
    assert.equal(listRequests(state).at(-1)?.searchParams.get('cursor'), 'cursor-25')
    const prev = wrapper.findAll('button').find((button) => button.text() === 'Previous')
    assert.ok(prev)
    await prev.trigger('click')
    await flushPromises()
    assert.equal(wrapper.findAll('tbody tr').length, 25)
    assert.equal(listRequests(state).at(-1)?.searchParams.get('cursor'), '')
  })

  it('applies search, filter expression, sort and per-page values', async () => {
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    await wrapper.get('#record-search').setValue('hello')
    await wrapper.get('#record-filter').setValue('status = "published"')
    await wrapper.get('#record-sort').setValue('-title')
    await wrapper.get('#record-per-page').setValue('50')
    await wrapper.get('form.record-toolbar').trigger('submit')
    await flushPromises()

    const url = lastListUrl(state)
    const filter = url.searchParams.get('filter') ?? ''
    assert.match(filter, /id ~ "hello"/)
    assert.match(filter, /title ~ "hello"/)
    assert.match(filter, /status ~ "hello"/)
    assert.match(filter, /\(status = "published"\)/)
    assert.equal(url.searchParams.get('sort'), '-title')
    assert.equal(url.searchParams.get('perPage'), '50')
    assert.equal(url.searchParams.get('cursor'), '')

    const cleared = wrapper.findAll('button').find((button) => button.text() === 'Clear')
    assert.ok(cleared)
    await cleared.trigger('click')
    await flushPromises()
    const reset = lastListUrl(state)
    assert.equal(reset.searchParams.get('filter'), null)
    assert.equal(reset.searchParams.get('sort'), '-title')
    assert.equal(reset.searchParams.get('perPage'), '50')
    assert.equal((wrapper.get('#record-search').element as HTMLInputElement).value, '')
    assert.equal((wrapper.get('#record-filter').element as HTMLInputElement).value, '')
  })

  it('falls back to page pagination when the server rejects cursor mode', async () => {
    const state = createRecordsState({ items: manyRecords(30), failCursor: true })
    const { wrapper } = await mountRecordsView(recordsApi(state))
    assert.equal(wrapper.findAll('tbody tr').length, 25)
    assert.match(wrapper.text(), /Page 1 of 2/)
    assert.match(wrapper.text(), /30 record\(s\)/)
    const firstCursorAttempt = listRequests(state)[0]
    assert.equal(firstCursorAttempt.searchParams.get('cursor'), '')
    const firstOffset = listRequests(state)[1]
    assert.equal(firstOffset.searchParams.has('cursor'), false)
    assert.equal(firstOffset.searchParams.get('page'), '1')

    const next = wrapper.findAll('button').find((button) => button.text() === 'Next')
    assert.ok(next)
    await next.trigger('click')
    await flushPromises()
    assert.equal(wrapper.findAll('tbody tr').length, 5)
    assert.equal(listRequests(state).at(-1)?.searchParams.get('page'), '2')
    assert.match(wrapper.text(), /Page 2 of 2/)
    const buttons = wrapper.findAll('button')
    const nextAfter = buttons.find((button) => button.text() === 'Next')
    assert.equal((nextAfter?.element as HTMLButtonElement).disabled, true)
  })

  it('changes visible columns from the column picker', async () => {
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const labels = wrapper.findAll('.column-picker-panel label')
    const createdLabel = labels.find((label) => label.text().includes('created'))
    assert.ok(createdLabel)
    await createdLabel.get('input').setValue(true)
    await flushPromises()
    assert.match(wrapper.findAll('thead th').map((cell) => cell.text()).join('|'), /created/)
    const photoLabel = labels.find((label) => label.text().includes('photo'))
    assert.ok(photoLabel)
    await photoLabel.get('input').setValue(false)
    const headers = wrapper.findAll('thead th').map((cell) => cell.text())
    assert.equal(headers.includes('photo'), false)
  })

  it('renders empty and error states with retry', async () => {
    const emptyState = createRecordsState({ items: [] })
    const empty = await mountRecordsView(recordsApi(emptyState))
    assert.match(empty.wrapper.text(), /No records found/)
    const failure = createRecordsState({ listFailure: 'Backend exploded.' })
    const failed = await mountRecordsView(recordsApi(failure))
    assert.match(failed.wrapper.text(), /Backend exploded\./)
    failure.listFailure = undefined
    const retry = failed.wrapper.findAll('button').find((button) => button.text() === 'Retry')
    assert.ok(retry)
    await retry.trigger('click')
    await flushPromises()
    assert.match(failed.wrapper.text(), /First post/)
  })

  it('does not crash when realtime is unavailable', async () => {
    vi.stubGlobal('EventSource', undefined)
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    assert.match(wrapper.text(), /Live: Unavailable/)
    assert.match(wrapper.text(), /Pause live updates/)
    assert.equal(sampleRecords.length, 3)
    assert.equal(FakeEventSource.instances.length, 0)
  })
})
