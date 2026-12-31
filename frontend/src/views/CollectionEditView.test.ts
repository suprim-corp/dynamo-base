import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, requestJSON, urlPath } from '../test_utils'
import {
  clickButton,
  editorApi,
  existingPosts,
  listResponse,
  mountEditorAt,
  setCheckbox,
  setRuleSuperuserOnly,
} from './collection_edit_test_utils'

beforeEach(() => {
  localStorage.clear()
  clearSession()
  authState.token = 'token'
  authState.expiresAt = Date.now() + 60_000
  authState.record = { id: 'su_1', email: 'admin@example.com' }
})

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

describe('CollectionEditView', () => {
  it('creates a collection with a field and public rule', async () => {
    const posted: Record<string, unknown>[] = []
    const fetchMock = editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([existingPosts])
      }
      if (path === '/api/collections' && method === 'POST') {
        const body = requestJSON(init)
        posted.push(body)
        const fields = body.fields as Record<string, unknown>[]
        return jsonResponse(200, {
          ...body,
          id: 'c_new',
          system: false,
          fields: [{ id: 'f_id', name: 'id', type: 'text', system: true }, ...fields],
        })
      }
      return undefined
    })
    const confirmSpy = vi.spyOn(window, 'confirm')
    confirmSpy.mockReturnValue(false)
    const { wrapper, router } = await mountEditorAt('/collections/new')

    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    await clickButton(wrapper, 'Add field')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('title')
    await setCheckbox(card, 'Required', true)
    await setRuleSuperuserOnly(wrapper, 'List / search rule superuser only', false)
    await setRuleSuperuserOnly(wrapper, 'Create rule superuser only', false)
    const createRule = wrapper.get('#rule-createRule')
    await createRule.setValue('@request.auth.id != ""')

    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(posted.length, 1)
    const payload = posted[0]
    const fields = payload.fields as Record<string, unknown>[]
    assert.equal(fields.length, 1)
    assert.equal(fields[0].name, 'title')
    assert.equal(fields[0].required, true)
    assert.equal(payload.type, 'base')
    assert.equal(payload.listRule, '')
    assert.equal(payload.viewRule, null)
    assert.equal(payload.createRule, '@request.auth.id != ""')
    assert.equal(router.currentRoute.value.name, 'collection-edit')
    assert.equal(router.currentRoute.value.params.collection, 'c_new')
    assert.match(wrapper.text(), /Collection created\./)
    assert.match(wrapper.text(), /Managed by the server/)
    assert.equal(confirmSpy.mock.calls.length, 0)
    assert.ok(fetchMock.mock.calls.length > 0)
  })

  it('updates an existing collection preserving system fields and rules', async () => {
    const patched: Record<string, unknown>[] = []
    editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([existingPosts])
      }
      if (path === '/api/collections/col_posts' && method === 'GET') {
        return jsonResponse(200, existingPosts)
      }
      if (path === '/api/collections/col_posts' && method === 'PATCH') {
        const body = requestJSON(init)
        patched.push(body)
        return jsonResponse(200, {
          ...existingPosts,
          name: body.name,
          fields: body.fields,
        })
      }
      return undefined
    })
    const { wrapper, router } = await mountEditorAt('/collections/col_posts')
    assert.match(wrapper.text(), /Managed by the server/)
    const nameInput = wrapper.get('#collection-name')
    assert.equal((nameInput.element as HTMLInputElement).value, 'posts')

    await nameInput.setValue('articles')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('headline')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(patched.length, 1)
    const payload = patched[0]
    assert.equal(payload.name, 'articles')
    assert.equal('type' in payload, false)
    const fields = payload.fields as Record<string, unknown>[]
    assert.equal(fields.length, 2)
    assert.equal(fields[0].name, 'id')
    assert.equal(fields[0].system, true)
    assert.equal(fields[1].name, 'headline')
    assert.equal(payload.listRule, '')
    assert.equal(payload.viewRule, null)
    assert.equal(payload.createRule, '@request.auth.id != ""')
    assert.equal(router.currentRoute.value.params.collection, 'col_posts')
    assert.match(wrapper.text(), /Changes saved\./)
  })

  it('validates required fields and duplicate names before sending', async () => {
    const fetchMock = editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const form = wrapper.get('form')
    await form.trigger('submit')
    assert.match(wrapper.text(), /Enter a collection name\./)

    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    await clickButton(wrapper, 'Add field')
    await clickButton(wrapper, 'Add field')
    const cards = wrapper.findAll('article.field-card')
    assert.equal(cards.length, 2)
    const first = cards[0].get('input[id^="field-name-"]')
    const second = cards[1].get('input[id^="field-name-"]')
    await first.setValue('title')
    await second.setValue('title')
    await form.trigger('submit')
    assert.match(wrapper.text(), /Duplicate field name "title"\./)

    const calls = fetchMock.mock.calls
    const posts = calls.filter((call) => {
      const method = call[1]?.method ?? 'GET'
      const path = urlPath(String(call[0]))
      return path === '/api/collections' && method === 'POST'
    })
    assert.equal(posts.length, 0)
  })
})
