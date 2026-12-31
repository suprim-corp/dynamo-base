import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, requestJSON } from '../test_utils'
import {
  editorApi,
  existingPosts,
  listResponse,
  mountEditorAt,
  setRuleMode,
} from './collection_edit_test_utils'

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

describe('CollectionEditView rule modes', () => {
  it('requires an explicit expression or public access before saving', async () => {
    const posted: Record<string, unknown>[] = []
    const fetchMock = editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([existingPosts])
      }
      if (path === '/api/collections' && method === 'POST') {
        const body = requestJSON(init)
        posted.push(body)
        return jsonResponse(200, {
          ...body,
          id: 'c_rules',
          fields: [{ id: 'f_id', name: 'id', type: 'text', system: true }],
        })
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    await setRuleMode(wrapper, 'listRule', 'expression')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.match(
      wrapper.text(),
      /Enter a filter expression or choose Public access explicitly\./,
    )
    assert.equal(posted.length, 0)

    await setRuleMode(wrapper, 'listRule', 'public')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(posted.length, 1)
    assert.equal(posted[0].listRule, '')
    assert.ok(fetchMock.mock.calls.length > 0)
  })

  it('retains a typed expression when toggling lock or public mode', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    await setRuleMode(wrapper, 'createRule', 'expression')
    const input = wrapper.get('#rule-createRule')
    await input.setValue('@request.auth.id != ""')
    await setRuleMode(wrapper, 'createRule', 'locked')
    const hidden = wrapper.find('#rule-createRule')
    assert.equal(hidden.exists(), false)
    await setRuleMode(wrapper, 'createRule', 'public')
    await setRuleMode(wrapper, 'createRule', 'expression')
    const restored = wrapper.get('#rule-createRule')
    assert.equal((restored.element as HTMLTextAreaElement).value, '@request.auth.id != ""')
  })
})
