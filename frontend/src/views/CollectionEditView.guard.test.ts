import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse } from '../test_utils'
import { editorApi, existingPosts, listResponse, mountEditorAt } from './collection_edit_test_utils'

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

function postsApi() {
  return editorApi((path, method) => {
    if (path === '/api/collections' && method === 'GET') {
      return listResponse([existingPosts])
    }
    if (path === '/api/collections/col_posts' && method === 'GET') {
      return jsonResponse(200, existingPosts)
    }
    return undefined
  })
}

describe('CollectionEditView guards and errors', () => {
  it('blocks navigation on unsaved changes and warns on beforeunload', async () => {
    postsApi()
    const { wrapper, router } = await mountEditorAt('/collections/col_posts')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('renamed')
    const unloadEvent = new Event('beforeunload', { cancelable: true })
    window.dispatchEvent(unloadEvent)
    assert.equal(unloadEvent.defaultPrevented, true)

    const confirmSpy = vi.spyOn(window, 'confirm')
    confirmSpy.mockReturnValue(false)
    await router.push('/collections')
    await flushPromises()
    assert.equal(router.currentRoute.value.name, 'collection-edit')
    assert.match(String(confirmSpy.mock.calls[0][0]), /unsaved changes/)

    confirmSpy.mockReturnValue(true)
    await router.push('/collections')
    await flushPromises()
    assert.equal(router.currentRoute.value.name, 'collections')
    assert.equal(confirmSpy.mock.calls.length, 2)
  })

  it('shows other collection errors as a banner', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      if (path === '/api/collections' && method === 'POST') {
        return jsonResponse(400, {
          status: 400,
          message: 'Something failed.',
          data: {},
        })
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()
    const alert = wrapper.get('.alert[role="alert"]')
    assert.match(alert.text(), /Something failed\./)
  })
})
