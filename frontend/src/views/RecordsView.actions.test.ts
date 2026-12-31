import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import {
  createRecordsState,
  listRequests,
  mountRecordsView,
  recordsApi,
} from './records_test_utils'
import { FakeEventSource, installFakeEventSource } from '../test_utils'

async function buttonByText(wrapper: Awaited<ReturnType<typeof mountRecordsView>>['wrapper'], text: string) {
  const button = wrapper.findAll('button').find((candidate) => candidate.text() === text)
  assert.ok(button, `missing button ${text}`)
  return button
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.useRealTimers()
  FakeEventSource.instances = []
})

describe('RecordsView actions and realtime', () => {
  it('refreshes on realtime events and pauses or resumes the stream', async () => {
    installFakeEventSource()
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const source = FakeEventSource.instances[0]
    assert.ok(source)
    source.emit('PB_CONNECT', { clientId: 'client-1' })
    await flushPromises()
    assert.match(wrapper.text(), /Live: Live/)
    const requestsBefore = listRequests(state).length

    vi.useFakeTimers()
    source.emit('col_posts/*', {
      action: 'update',
      record: { id: 'rec1', title: 'Changed elsewhere' },
    })
    await vi.advanceTimersByTimeAsync(200)
    vi.useRealTimers()
    await flushPromises()
    assert.equal(listRequests(state).length, requestsBefore + 1)

    const pause = await buttonByText(wrapper, 'Pause live updates')
    await pause.trigger('click')
    assert.equal(source.closed, true)
    assert.match(wrapper.text(), /Live: Paused/)
    const requestsPaused = listRequests(state).length
    source.emit('col_posts/*', { action: 'update', record: { id: 'rec1' } })
    await flushPromises()
    assert.equal(listRequests(state).length, requestsPaused)

    const resume = await buttonByText(wrapper, 'Resume live updates')
    await resume.trigger('click')
    assert.equal(FakeEventSource.instances.length, 2)
    assert.equal((resume.element as HTMLButtonElement).getAttribute('aria-pressed'), 'false')
  })

  it('confirms and deletes one record after cancelling once', async () => {
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const deleteButton = wrapper.get('button[aria-label="Delete record rec1"]')
    await deleteButton.trigger('click')
    let dialog = wrapper.get('[role="dialog"]')
    assert.match(dialog.text(), /Permanently delete record "rec1"/)
    const cancel = dialog.findAll('button').find((button) => button.text() === 'Cancel')
    assert.ok(cancel)
    await cancel.trigger('click')
    assert.equal(wrapper.find('[role="dialog"]').exists(), false)
    assert.equal(state.items.length, 3)

    await deleteButton.trigger('click')
    dialog = wrapper.get('[role="dialog"]')
    const confirm = dialog.findAll('button').find((button) => button.text() === 'Delete record')
    assert.ok(confirm)
    await confirm.trigger('click')
    await flushPromises()
    assert.equal(state.items.length, 2)
    assert.match(wrapper.text(), /Deleted 1 record\(s\)\./)
    assert.doesNotMatch(wrapper.text(), /First post/)
  })

  it('bulk deletes selected records and reports partial failures', async () => {
    const state = createRecordsState()
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const selectAll = wrapper.get('#select-all-records')
    await selectAll.setValue(true)
    const bulk = await buttonByText(wrapper, 'Delete selected (3)')
    await bulk.trigger('click')
    let dialog = wrapper.get('[role="dialog"]')
    assert.match(dialog.text(), /Permanently delete 3 selected records/)
    const confirm = dialog.findAll('button').find((button) => button.text() === 'Delete records')
    assert.ok(confirm)
    await confirm.trigger('click')
    await flushPromises()
    assert.equal(state.items.length, 0)
    assert.match(wrapper.text(), /Deleted 3 record\(s\)\./)
    assert.match(wrapper.text(), /No records found/)

    const failing = createRecordsState({ deleteFailure: 'Permission denied.' })
    const second = await mountRecordsView(recordsApi(failing))
    await second.wrapper.get('#select-record-rec1').setValue(true)
    await (await buttonByText(second.wrapper, 'Delete selected (1)')).trigger('click')
    dialog = second.wrapper.get('[role="dialog"]')
    const failConfirm = dialog
      .findAll('button')
      .find((button) => button.text() === 'Delete record')
    assert.ok(failConfirm)
    await failConfirm.trigger('click')
    await flushPromises()
    assert.equal(failing.items.length, 3)
    assert.match(second.wrapper.text(), /could not be deleted\. Permission denied\./)
    const retry = second.wrapper
      .findAll('button')
      .find((button) => button.text() === 'Delete selected (1)')
    assert.ok(retry)
  })

  it('shows collection load errors with a retry action', async () => {
    const state = createRecordsState({ collectionFailure: 'Missing collection.' })
    const { wrapper } = await mountRecordsView(recordsApi(state))
    assert.match(wrapper.text(), /Missing collection\./)
    state.collectionFailure = undefined
    const retry = await buttonByText(wrapper, 'Retry')
    await retry.trigger('click')
    await flushPromises()
    assert.match(wrapper.text(), /First post/)
  })

  it('keeps Previous reachable when deleting every record on a later page', async () => {
    const items = Array.from({ length: 30 }, (_, index) => ({
      id: `bulk-${index + 1}`,
      title: `Row ${index + 1}`,
      status: 'draft',
      author: '',
      photo: '',
    }))
    const state = createRecordsState({ items, failCursor: true })
    const { wrapper } = await mountRecordsView(recordsApi(state))
    const next = await buttonByText(wrapper, 'Next')
    await next.trigger('click')
    await flushPromises()
    assert.equal(wrapper.findAll('tbody tr').length, 5)
    assert.match(wrapper.text(), /Page 2 of 2/)

    await wrapper.get('#select-all-records').setValue(true)
    const bulk = await buttonByText(wrapper, 'Delete selected (5)')
    await bulk.trigger('click')
    const dialog = wrapper.get('[role="dialog"]')
    const confirm = dialog
      .findAll('button')
      .find((button) => button.text() === 'Delete records')
    assert.ok(confirm)
    await confirm.trigger('click')
    await flushPromises()

    assert.equal(state.items.length, 25)
    assert.match(wrapper.text(), /Deleted 5 record\(s\)\./)
    assert.match(wrapper.text(), /This page is empty\. Use Previous/)
    const previous = await buttonByText(wrapper, 'Previous')
    assert.equal((previous.element as HTMLButtonElement).disabled, false)
    await previous.trigger('click')
    await flushPromises()
    assert.equal(wrapper.findAll('tbody tr').length, 25)
    assert.match(wrapper.text(), /Page 1 of 1/)
  })
})
