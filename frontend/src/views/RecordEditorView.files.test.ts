import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import {
  createEditorState,
  editorApi,
  fieldScope,
  mountRecordEditor,
} from './record_editor_test_utils'

async function chooseFile(
  wrapper: Awaited<ReturnType<typeof mountRecordEditor>>['wrapper'],
  name: string,
  file: File,
): Promise<void> {
  const input = fieldScope(wrapper, name).get('input[type="file"]')
  Object.defineProperty(input.element, 'files', {
    value: [file],
    configurable: true,
  })
  await input.trigger('change')
}

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('RecordEditorView files', () => {
  it('uploads new files as multipart form data on create', async () => {
    const state = createEditorState()
    state.createdRecord = { id: 'rec_new', title: 'With file', photo: 'stored_new.png' }
    const { wrapper, router } = await mountRecordEditor(
      '/collections/col_posts/records/new',
      editorApi(state),
    )
    await fieldScope(wrapper, 'title').get('input').setValue('With file')
    const file = new File(['image-bytes'], 'new.png', { type: 'image/png' })
    await chooseFile(wrapper, 'photo', file)
    assert.match(fieldScope(wrapper, 'photo').text(), /new.png/)

    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const body = state.lastPostBody
    assert.ok(body instanceof FormData)
    assert.equal(body.get('title'), 'With file')
    assert.equal(body.get('views'), '')
    assert.equal(body.get('published'), 'false')
    assert.equal(body.get('tags'), '')
    assert.equal(body.get('meta'), 'null')
    const uploaded = body.get('photo')
    assert.ok(uploaded instanceof File)
    assert.equal(uploaded.name, 'new.png')
    assert.equal(router.currentRoute.value.name, 'record-edit')
    assert.match(wrapper.text(), /Record created\./)
    assert.equal(state.fileTokenRequests, 0)
  })

  it('requests a file token for protected existing files and sends removals', async () => {
    const state = createEditorState()
    state.collection = {
      ...state.collection,
      fields: state.collection.fields?.map((field) =>
        field.name === 'photo' ? { ...field, protected: true } : field,
      ),
    }
    state.record = {
      id: 'rec1',
      title: 'Secret file',
      photo: 'secret.png',
    }
    state.updatedRecord = { id: 'rec1', title: 'Secret file' }
    state.fileToken = 'file-token'
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    assert.equal(state.fileTokenRequests, 1)
    const photo = fieldScope(wrapper, 'photo')
    assert.equal(
      photo.get('a.file-link').attributes('href'),
      '/api/files/col_posts/rec1/secret.png?token=file-token&download=1',
    )
    assert.equal(
      photo.get('img.file-thumb').attributes('src'),
      '/api/files/col_posts/rec1/secret.png?token=file-token',
    )

    await photo.get('button[aria-label="Remove secret.png"]').trigger('click')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    assert.ok(typeof state.lastPatchBody === 'string')
    const body = JSON.parse(state.lastPatchBody) as Record<string, unknown>
    assert.deepEqual(body['photo-'], ['secret.png'])
    assert.equal(body.photo, undefined)
  })

  it('shows a protected preview warning when the file token request fails', async () => {
    const state = createEditorState()
    state.collection = {
      ...state.collection,
      fields: state.collection.fields?.map((field) =>
        field.name === 'photo' ? { ...field, protected: true } : field,
      ),
    }
    state.record = { id: 'rec1', title: 'Secret file', photo: 'secret.png' }
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    assert.equal(state.fileTokenRequests, 1)
    assert.match(wrapper.text(), /Forbidden/)
    assert.equal(fieldScope(wrapper, 'photo').find('a.file-link').exists(), false)
    assert.match(fieldScope(wrapper, 'photo').text(), /Waiting for a file token/)
  })
})
