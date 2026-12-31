import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import type { RecordItem } from '../lib/records'
import {
  createEditorState,
  editorApi,
  fieldScope,
  mountRecordEditor,
} from './record_editor_test_utils'
import { FakeEventSource, installFakeEventSource } from '../test_utils'

const record: RecordItem = {
  id: 'rec1',
  title: 'Original title',
  views: 1,
  published: false,
  status: 'draft',
  tags: [],
  meta: null,
  due: null,
  author: '',
  photo: '',
}

async function flushEditor(): Promise<void> {
  await flushPromises()
  await flushPromises()
}

afterEach(() => {
  vi.unstubAllGlobals()
  FakeEventSource.instances = []
})

describe('RecordEditorView realtime', () => {
  it('reloads a clean record when an update event arrives', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    assert.ok(source)
    assert.equal(source.url, '/api/realtime')
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()
    assert.equal(state.recordGets, 1)

    state.record = { ...state.record, title: 'Remote title' } as RecordItem
    source.emit('col_posts/rec1', {
      action: 'update',
      record: { id: 'rec1', title: 'Remote title' },
    })
    await flushEditor()
    assert.equal(state.recordGets, 2)
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Remote title',
    )
    assert.doesNotMatch(wrapper.text(), /unsaved edits were kept/i)
  })

  it('keeps unsaved edits when a remote update arrives and offers reload', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()
    await fieldScope(wrapper, 'title').get('input').setValue('Local edit')

    state.record = { ...record, title: 'Remote title' }
    source.emit('col_posts/rec1', { action: 'update', record: { id: 'rec1' } })
    await flushEditor()
    assert.equal(state.recordGets, 1)
    assert.match(wrapper.text(), /updated in another session\. Your unsaved edits were kept/)
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Local edit',
    )

    const reload = wrapper.findAll('button').find(
      (button) => button.text() === 'Discard changes and reload',
    )
    assert.ok(reload)
    await reload.trigger('click')
    await flushEditor()
    assert.equal(state.recordGets, 2)
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Remote title',
    )
    assert.doesNotMatch(wrapper.text(), /updated in another session/)
  })

  it('disables saving after a remote delete while keeping current values visible', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()
    await fieldScope(wrapper, 'title').get('input').setValue('Unsaved')

    source.emit('col_posts/rec1', { action: 'delete', record: { id: 'rec1' } })
    await flushEditor()
    assert.match(wrapper.text(), /deleted in another session/)
    const submit = wrapper.get('button[type="submit"]')
    assert.equal((submit.element as HTMLButtonElement).disabled, true)
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Unsaved',
    )
  })
})
