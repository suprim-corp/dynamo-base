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

interface Deferred {
  promise: Promise<void>
  resolve: () => void
}

function deferred(): Deferred {
  let resolve: () => void = () => undefined
  const promise = new Promise<void>((done) => {
    resolve = done
  })
  return { promise, resolve }
}

async function until(check: () => boolean): Promise<void> {
  for (let i = 0; i < 100; i += 1) {
    if (check()) {
      return
    }
    await Promise.resolve()
  }
  throw new Error('condition was not reached')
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

  it('discards an in-flight silent reload when the user edits during the fetch', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()

    const gate = deferred()
    state.beforeGetRecord = () => gate.promise
    state.record = { ...record, title: 'Remote title' }
    source.emit('col_posts/rec1', { action: 'update', record: { id: 'rec1' } })
    await until(() => state.recordGets === 2)
    await fieldScope(wrapper, 'title').get('input').setValue('Typed during reload')
    gate.resolve()
    await flushEditor()

    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Typed during reload',
    )
    assert.match(
      wrapper.text(),
      /updated in another session\. Your unsaved edits were kept/,
    )
  })

  it('does not let an in-flight silent reload overwrite a completed save', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()

    const gate = deferred()
    state.beforeGetRecord = () => gate.promise
    state.record = { ...record, title: 'Remote stale' }
    state.updatedRecord = { ...record, title: 'Saved response' }
    source.emit('col_posts/rec1', { action: 'update', record: { id: 'rec1' } })
    await until(() => state.recordGets === 2)
    await fieldScope(wrapper, 'title').get('input').setValue('Local save')
    await wrapper.get('form').trigger('submit')
    await flushEditor()
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Saved response',
    )
    gate.resolve()
    await flushEditor()
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Saved response',
    )
    assert.doesNotMatch(wrapper.text(), /updated in another session/)
  })

  it('keeps dirty tracking when a silent reload fails', async () => {
    installFakeEventSource()
    const state = createEditorState({ record: { ...record } })
    const { wrapper, router } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    const source = FakeEventSource.instances[0]
    source.emit('PB_CONNECT', { clientId: 'editor-client' })
    await flushEditor()
    state.recordGetFailure = 'Network down'
    source.emit('col_posts/rec1', { action: 'update', record: { id: 'rec1' } })
    await flushEditor()
    assert.match(wrapper.text(), /could not be reloaded automatically/)
    assert.equal(
      (fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value,
      'Original title',
    )

    await fieldScope(wrapper, 'title').get('input').setValue('Edited after failure')
    const confirm = vi.spyOn(window, 'confirm')
      .mockReturnValueOnce(false)
    await router.push('/collections/col_posts/records')
    await flushPromises()
    assert.equal(confirm.mock.calls.length, 1)
    assert.equal(router.currentRoute.value.name, 'record-edit')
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
