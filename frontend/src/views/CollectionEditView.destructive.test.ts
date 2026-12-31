import assert from 'node:assert/strict'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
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

function postsPatchApi(patched: Record<string, unknown>[]) {
  return editorApi((path, method, init) => {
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
}

function dialogButton(wrapper: VueWrapper, text: string) {
  const dialog = wrapper.get('[role="dialog"]')
  const buttons = dialog.findAll('button')
  const button = buttons.find((candidate) => {
    const label = candidate.text()
    return label === text
  })
  assert.ok(button, `missing dialog button ${text}`)
  return button
}

describe('CollectionEditView destructive save confirmation', () => {
  it('confirms removed fields before saving and aborts on cancel', async () => {
    const patched: Record<string, unknown>[] = []
    postsPatchApi(patched)
    const { wrapper } = await mountEditorAt('/collections/col_posts')
    const remove = wrapper.get('button[aria-label="Remove title"]')
    await remove.trigger('click')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(patched.length, 0)
    const dialog = wrapper.get('[role="dialog"]')
    const text = dialog.text()
    assert.match(text, /Confirm destructive schema changes/)
    assert.match(text, /"title"/)
    assert.match(text, /stored data and files/)

    const cancel = dialogButton(wrapper, 'Cancel')
    await cancel.trigger('click')
    const dialogAfterCancel = wrapper.find('[role="dialog"]')
    assert.equal(dialogAfterCancel.exists(), false)
    assert.equal(patched.length, 0)

    await form.trigger('submit')
    await flushPromises()
    const confirm = dialogButton(wrapper, 'Remove fields and save')
    await confirm.trigger('click')
    await flushPromises()

    assert.equal(patched.length, 1)
    const fields = patched[0].fields as Record<string, unknown>[]
    assert.equal(fields.length, 1)
    assert.equal(fields[0].name, 'id')
    assert.match(wrapper.text(), /Changes saved\./)
  })

  it('confirms renamed fields before saving', async () => {
    const patched: Record<string, unknown>[] = []
    postsPatchApi(patched)
    const { wrapper } = await mountEditorAt('/collections/col_posts')
    const card = wrapper.get('article.field-card')
    const fieldName = card.get('input[id^="field-name-"]')
    await fieldName.setValue('headline')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(patched.length, 0)
    const dialog = wrapper.get('[role="dialog"]')
    const text = dialog.text()
    assert.match(text, /"title"/)
    assert.match(text, /stored data and files/)
    const cancel = dialogButton(wrapper, 'Cancel')
    await cancel.trigger('click')
    const dialogAfterCancel = wrapper.find('[role="dialog"]')
    assert.equal(dialogAfterCancel.exists(), false)
    assert.equal(patched.length, 0)
  })

  it('validates the form before opening the destructive prompt', async () => {
    const patched: Record<string, unknown>[] = []
    postsPatchApi(patched)
    const { wrapper } = await mountEditorAt('/collections/col_posts')
    const remove = wrapper.get('button[aria-label="Remove title"]')
    await remove.trigger('click')
    await setRuleMode(wrapper, 'updateRule', 'expression')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.match(
      wrapper.text(),
      /Enter a filter expression or choose Public access explicitly\./,
    )
    const dialog = wrapper.find('[role="dialog"]')
    assert.equal(dialog.exists(), false)
    assert.equal(patched.length, 0)

    await setRuleMode(wrapper, 'updateRule', 'locked')
    await form.trigger('submit')
    await flushPromises()
    const opened = wrapper.get('[role="dialog"]')
    assert.match(opened.text(), /Confirm destructive schema changes/)
    assert.equal(patched.length, 0)
  })

  it('confirms field type changes before saving', async () => {
    const patched: Record<string, unknown>[] = []
    postsPatchApi(patched)
    const { wrapper } = await mountEditorAt('/collections/col_posts')
    const card = wrapper.get('article.field-card')
    const typeSelect = card.get('select[id^="field-type-"]')
    await typeSelect.setValue('number')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(patched.length, 0)
    const dialog = wrapper.get('[role="dialog"]')
    const text = dialog.text()
    assert.match(text, /"title" \(text → number\)/)
    assert.match(text, /discard existing stored values/)

    const confirm = dialogButton(wrapper, 'Change types and save')
    await confirm.trigger('click')
    await flushPromises()

    assert.equal(patched.length, 1)
    const fields = patched[0].fields as Record<string, unknown>[]
    assert.equal(fields[1].type, 'number')
  })
})
