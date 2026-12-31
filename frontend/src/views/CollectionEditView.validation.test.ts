import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import { urlPath } from '../test_utils'
import { clickButton, editorApi, listResponse, mountEditorAt } from './collection_edit_test_utils'

beforeEach(() => {
  localStorage.clear()
  clearSession()
  authState.token = 'token'
  authState.expiresAt = Date.now() + 60_000
  authState.record = { id: 'su_1', email: 'admin@example.com' }
})

afterEach(() => {
  vi.restoreAllMocks()
  vi.unstubAllGlobals()
  clearSession()
})

type FetchCall = readonly [RequestInfo | URL, RequestInit?]

function postCalls(calls: ReadonlyArray<FetchCall>) {
  return calls.filter((call) => {
    const method = call[1]?.method ?? 'GET'
    const path = urlPath(String(call[0]))
    return path === '/api/collections' && method === 'POST'
  })
}

describe('CollectionEditView client validation', () => {
  it('rejects _superusers as a new collection name', async () => {
    const fetchMock = editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('_superusers')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.match(
      wrapper.text(),
      /Collection names starting with an underscore are reserved\./,
    )
    assert.equal(postCalls(fetchMock.mock.calls).length, 0)
  })

  it('reserves system field names and rejects empty select options', async () => {
    const fetchMock = editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    await clickButton(wrapper, 'Add field')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('id')
    const form = wrapper.get('form')
    await form.trigger('submit')
    assert.match(wrapper.text(), /The field name "id" is reserved\./)
    assert.equal(postCalls(fetchMock.mock.calls).length, 0)

    await fieldName.setValue('status')
    const typeSelect = card.get('select[id^="field-type-"]')
    await typeSelect.setValue('select')
    await form.trigger('submit')
    assert.match(wrapper.text(), /Add at least one option for this select field\./)
    assert.equal(postCalls(fetchMock.mock.calls).length, 0)
  })

  it('reserves auth system names such as email', async () => {
    const fetchMock = editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('users')
    const typeSelect = wrapper.get('#collection-type')
    await typeSelect.setValue('auth')
    await clickButton(wrapper, 'Add field')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('email')
    const form = wrapper.get('form')
    await form.trigger('submit')
    assert.match(wrapper.text(), /The field name "email" is reserved\./)
    assert.equal(postCalls(fetchMock.mock.calls).length, 0)
  })
})
