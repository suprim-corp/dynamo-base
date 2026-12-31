import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import type { CollectionRecord } from '../lib/collections'
import { jsonResponse, requestJSON } from '../test_utils'
import {
  clickButton,
  editorApi,
  existingPosts,
  listResponse,
  mountEditorAt,
  setCheckbox,
} from './collection_edit_test_utils'

const systemSuperusers: CollectionRecord = {
  id: 'pbc_superusers',
  name: '_superusers',
  type: 'auth',
  system: true,
  fields: [
    { id: 'f_id', name: 'id', type: 'text', system: true },
    { id: 'f_pass', name: 'password', type: 'password', system: true },
    { id: 'f_token', name: 'tokenKey', type: 'text', system: true },
  ],
}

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

describe('CollectionEditView flows', () => {
  it('maps server validation errors to fields and rules', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      if (path === '/api/collections' && method === 'POST') {
        return jsonResponse(400, {
          status: 400,
          message: 'Failed to create collection.',
          data: {
            name: { code: 'validation_invalid', message: 'Name is already used.' },
            fields: { code: 'validation_invalid', message: 'Field "title" is invalid.' },
            listRule: { code: 'validation_invalid', message: 'Invalid rule expression.' },
          },
        })
      }
      return undefined
    })
    const { wrapper, router } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('posts')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    const text = wrapper.text()
    assert.match(text, /Name is already used\./)
    assert.match(text, /Field "title" is invalid\./)
    assert.match(text, /Invalid rule expression\./)
    assert.equal(router.currentRoute.value.name, 'collection-new')
  })

  it('duplicates a collection without copying system fields', async () => {
    const posted: Record<string, unknown>[] = []
    editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([existingPosts])
      }
      if (path === '/api/collections/col_posts' && method === 'GET') {
        return jsonResponse(200, existingPosts)
      }
      if (path === '/api/collections' && method === 'POST') {
        const body = requestJSON(init)
        posted.push(body)
        return jsonResponse(200, {
          ...body,
          id: 'c_copy',
          system: false,
          fields: [{ id: 'f_sys', name: 'id', type: 'text', system: true }],
        })
      }
      return undefined
    })
    const { wrapper, router } = await mountEditorAt('/collections/new?duplicate=col_posts')
    const nameInput = wrapper.get('#collection-name')
    assert.equal((nameInput.element as HTMLInputElement).value, 'posts_copy')
    assert.doesNotMatch(wrapper.text(), /Managed by the server/)
    const cards = wrapper.findAll('article.field-card')
    assert.equal(cards.length, 1)
    const fieldName = cards[0].get('input[id^="field-name-"]')
    assert.equal((fieldName.element as HTMLInputElement).value, 'title')

    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(posted.length, 1)
    const payload = posted[0]
    const fields = payload.fields as Record<string, unknown>[]
    assert.equal(fields.length, 1)
    assert.equal(fields[0].name, 'title')
    assert.equal(fields[0].id, undefined)
    assert.equal(router.currentRoute.value.name, 'collection-edit')
    assert.equal(router.currentRoute.value.params.collection, 'c_copy')
  })

  it('creates a relation field targeting another collection', async () => {
    const posted: Record<string, unknown>[] = []
    const authorCollection: CollectionRecord = {
      id: 'col_authors',
      name: 'authors',
      type: 'base',
      fields: [],
    }
    editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([authorCollection])
      }
      if (path === '/api/collections' && method === 'POST') {
        const body = requestJSON(init)
        posted.push(body)
        return jsonResponse(200, {
          ...body,
          id: 'c_books',
          system: false,
          fields: [{ id: 'f_sys', name: 'id', type: 'text', system: true }],
        })
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const nameInput = wrapper.get('#collection-name')
    await nameInput.setValue('books')
    await clickButton(wrapper, 'Add field')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('author')
    const typeSelect = card.get('select[id^="field-type-"]')
    await typeSelect.setValue('relation')
    const targetSelect = card.get('select[id$="-target"]')
    await targetSelect.setValue('col_authors')
    await setCheckbox(card, 'Required', true)
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(posted.length, 1)
    const fields = posted[0].fields as Record<string, unknown>[]
    assert.equal(fields.length, 1)
    assert.equal(fields[0].type, 'relation')
    assert.equal(fields[0].collectionId, 'col_authors')
    assert.equal(fields[0].required, true)
    assert.equal(fields[0].maxSelect, 1)
  })

  it('renders system collection fields read-only', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([systemSuperusers])
      }
      if (path === '/api/collections/pbc_superusers' && method === 'GET') {
        return jsonResponse(200, systemSuperusers)
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/pbc_superusers')
    const nameInput = wrapper.get('#collection-name')
    const typeSelect = wrapper.get('#collection-type')
    assert.equal((nameInput.element as HTMLInputElement).disabled, true)
    assert.equal((typeSelect.element as HTMLSelectElement).disabled, true)
    assert.match(wrapper.text(), /System collections cannot be renamed\./)
    assert.match(wrapper.text(), /tokenKey/)
    assert.equal(wrapper.findAll('article.field-card').length, 0)
  })
})
