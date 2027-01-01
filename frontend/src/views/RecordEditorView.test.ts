import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, describe, it, vi } from 'vitest'
import type { CollectionRecord } from '../lib/collections'
import type { RecordItem } from '../lib/records'
import {
  clickButton,
  createEditorState,
  editorApi,
  fieldScope,
  jsonBody,
  mountRecordEditor,
} from './record_editor_test_utils'

const existingRecord: RecordItem = {
  id: 'rec1',
  title: 'Saved title',
  body: '<p>Body</p>',
  views: 7,
  published: true,
  status: 'draft',
  tags: ['news'],
  meta: { ok: true },
  due: '2026-02-03T04:05:06.000Z',
  author: 'author1',
  photo: 'pic.png',
  created: '2026-01-01T00:00:00.000Z',
  updated: '2026-01-02T00:00:00.000Z',
  expand: { author: { id: 'author1', name: 'Ada Lovelace' } },
}

afterEach(() => {
  vi.unstubAllGlobals()
  vi.restoreAllMocks()
})

describe('RecordEditorView', () => {
  it('renders all field types and creates a typed record with a relation', async () => {
    const state = createEditorState()
    state.createdRecord = {
      id: 'rec_new',
      title: 'New post',
      views: 42,
      published: true,
      status: 'published',
      tags: ['news', 'go'],
      meta: { theme: 'dark', count: 2 },
      due: '2026-05-01T12:30:00.000Z',
      author: 'author1',
      expand: { author: { id: 'author1', name: 'Ada Lovelace' } },
    }
    const { wrapper, router } = await mountRecordEditor(
      '/collections/col_posts/records/new',
      editorApi(state),
    )
    assert.match(wrapper.text(), /New record/)
    assert.match(wrapper.text(), /posts/)
    assert.match(wrapper.text(), /record ID is generated when you save/)

    await fieldScope(wrapper, 'title').get('input').setValue('New post')
    await fieldScope(wrapper, 'body').get('textarea').setValue('<p>Hello</p>')
    await fieldScope(wrapper, 'views').get('input').setValue('42')
    await fieldScope(wrapper, 'published').get('input[type="checkbox"]').setValue(true)
    await fieldScope(wrapper, 'status').get('select').setValue('published')
    const tagLabels = fieldScope(wrapper, 'tags').findAll('.checkbox-grid label')
    for (const option of ['news', 'go']) {
      const label = tagLabels.find((candidate) => candidate.text().includes(option))
      assert.ok(label)
      await label.get('input').setValue(true)
    }
    await fieldScope(wrapper, 'meta').get('textarea').setValue('{"theme":"dark","count":2}')
    await fieldScope(wrapper, 'due').get('input').setValue('2026-05-01T12:30:00')
    const relation = fieldScope(wrapper, 'author')
    await relation.get('.relation-search').trigger('focus')
    await flushPromises()
    await relation.get('.relation-result').trigger('click')
    assert.match(relation.text(), /Ada Lovelace/)

    assert.ok(wrapper.find('button[type="submit"]').exists())
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    assert.ok(state.lastPostBody)
    const body = jsonBody(state.lastPostBody)
    assert.equal(body.title, 'New post')
    assert.equal(body.body, '<p>Hello</p>')
    assert.equal(body.views, 42)
    assert.equal(body.published, true)
    assert.equal(body.status, 'published')
    assert.deepEqual(body.tags, ['news', 'go'])
    assert.deepEqual(body.meta, { theme: 'dark', count: 2 })
    assert.equal(body.due, new Date('2026-05-01T12:30:00').toISOString())
    assert.equal(body.author, 'author1')
    assert.equal(body.photo, undefined)
    assert.equal(router.currentRoute.value.name, 'record-edit')
    assert.equal(router.currentRoute.value.params.id, 'rec_new')
    assert.match(wrapper.text(), /Record created\./)
    assert.equal(state.fileTokenRequests, 0)
  })

  it('loads an existing record with expanded relations and saves changes', async () => {
    const state = createEditorState({
      record: { ...existingRecord },
      updatedRecord: { ...existingRecord, title: 'Updated title' },
    })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    assert.match(wrapper.text(), /Edit record/)
    assert.equal((fieldScope(wrapper, 'title').get('input').element as HTMLInputElement).value, 'Saved title')
    assert.equal((fieldScope(wrapper, 'body').get('textarea').element as HTMLTextAreaElement).value, '<p>Body</p>')
    assert.equal((fieldScope(wrapper, 'views').get('input').element as HTMLInputElement).value, '7')
    assert.equal(
      (fieldScope(wrapper, 'published').get('input').element as HTMLInputElement).checked,
      true,
    )
    assert.match(fieldScope(wrapper, 'author').text(), /Ada Lovelace/)
    assert.match(fieldScope(wrapper, 'photo').text(), /pic.png/)
    assert.match(fieldScope(wrapper, 'meta').get('textarea').element?.value ?? '', /"ok": true/)

    await fieldScope(wrapper, 'title').get('input').setValue('Updated title')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    const body = jsonBody(state.lastPatchBody)
    assert.equal(body.title, 'Updated title')
    assert.equal(body.body, '<p>Body</p>')
    assert.equal(body.views, 7)
    assert.equal(body.published, true)
    assert.equal(body.status, 'draft')
    assert.deepEqual(body.tags, ['news'])
    assert.deepEqual(body.meta, { ok: true })
    assert.equal(body.due, existingRecord.due)
    assert.equal(body.author, 'author1')
    assert.equal(body.photo, undefined)
    assert.match(wrapper.text(), /Changes saved\./)
    assert.equal(state.recordGets, 1)
  })

  it('keeps password blank on edit unless a new password is entered', async () => {
    const usersCollection: CollectionRecord = {
      id: 'col_users',
      name: 'users',
      type: 'auth',
      fields: [
        { name: 'id', type: 'text', system: true },
        { name: 'email', type: 'email', system: true, required: true },
        { name: 'password', type: 'password', system: true, hidden: true },
        { name: 'emailVisibility', type: 'bool', system: true },
        { name: 'verified', type: 'bool', system: true },
        { name: 'tokenKey', type: 'text', system: true, hidden: true },
      ],
    }
    const userRecord: RecordItem = {
      id: 'usr1',
      email: 'user@example.com',
      emailVisibility: true,
      verified: true,
    }
    const state = createEditorState({
      collection: usersCollection,
      record: userRecord,
      updatedRecord: userRecord,
    })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_users/records/usr1',
      editorApi(state),
    )
    assert.match(wrapper.text(), /password/)
    assert.doesNotMatch(wrapper.text(), /tokenKey/)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    let body = jsonBody(state.lastPatchBody)
    assert.equal(body.password, undefined)
    assert.equal(body.passwordConfirm, undefined)
    assert.equal(body.email, 'user@example.com')
    assert.equal(body.verified, true)

    await fieldScope(wrapper, 'password').get('input').setValue('new-password-1')
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    body = jsonBody(state.lastPatchBody)
    assert.equal(body.password, 'new-password-1')
    assert.equal(body.passwordConfirm, 'new-password-1')
  })

  it('maps server validation errors to the matching field', async () => {
    const state = createEditorState({
      record: { ...existingRecord },
      patchError: {
        status: 400,
        body: {
          status: 400,
          message: 'An error occurred while validating the submitted data.',
          data: { title: { code: 'validation_invalid', message: 'Title is already used.' } },
        },
      },
    })
    const { wrapper } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    assert.match(wrapper.text(), /Title is already used\./)
    assert.equal(
      fieldScope(wrapper, 'title').get('input').attributes('aria-invalid'),
      'true',
    )
  })

  it('confirms and deletes the record, then returns to the records list', async () => {
    const state = createEditorState({ record: { ...existingRecord } })
    const { wrapper, router } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    await clickButton(wrapper, 'Delete record')
    let dialog = wrapper.get('[role="dialog"]')
    assert.match(dialog.text(), /Permanently delete record 'rec1'/)
    await clickButton(dialog, 'Cancel')
    assert.equal(state.deletes, 0)
    await clickButton(wrapper, 'Delete record')
    dialog = wrapper.get('[role="dialog"]')
    await clickButton(dialog, 'Delete record')
    await flushPromises()
    assert.equal(state.deletes, 1)
    assert.equal(router.currentRoute.value.name, 'records')
    assert.equal(router.currentRoute.value.params.collection, 'col_posts')
  })

  it('blocks navigation while dirty unless the user confirms', async () => {
    const state = createEditorState({ record: { ...existingRecord } })
    const { wrapper, router } = await mountRecordEditor(
      '/collections/col_posts/records/rec1',
      editorApi(state),
    )
    await fieldScope(wrapper, 'title').get('input').setValue('Dirty title')
    const confirm = vi.spyOn(window, 'confirm')
    confirm.mockReturnValueOnce(false)
    await router.push('/collections/col_posts/records')
    await flushPromises()
    assert.equal(confirm.mock.calls.length, 1)
    assert.equal(router.currentRoute.value.name, 'record-edit')

    confirm.mockReturnValueOnce(true)
    await router.push('/collections/col_posts/records')
    await flushPromises()
    assert.equal(router.currentRoute.value.name, 'records')
  })
})
