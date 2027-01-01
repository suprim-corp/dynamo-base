import assert from 'node:assert/strict'
import { flushPromises } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import { jsonResponse, requestJSON } from '../test_utils'
import {
  clickButton,
  editorApi,
  listResponse,
  mountEditorAt,
  setCheckbox,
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

interface OAuth2Payload {
  enabled: boolean
  providers: Record<string, unknown>[]
}

async function chooseAuthType(wrapper: Awaited<ReturnType<typeof mountEditorAt>>['wrapper']) {
  const nameInput = wrapper.get('#collection-name')
  await nameInput.setValue('members')
  const typeSelect = wrapper.get('#collection-type')
  await typeSelect.setValue('auth')
  await flushPromises()
}

describe('CollectionEditView authentication options', () => {
  it('hides the authentication section for base collections', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    const initialText = wrapper.text()
    assert.equal(initialText.includes('Authentication'), false)
    const typeSelect = wrapper.get('#collection-type')
    await typeSelect.setValue('auth')
    assert.match(wrapper.text(), /Authentication/)
  })

  it('sends password, OTP, MFA and OAuth2 options without any secret value', async () => {
    const posted: Record<string, unknown>[] = []
    editorApi((path, method, init) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      if (path === '/api/collections' && method === 'POST') {
        const body = requestJSON(init)
        posted.push(body)
        return jsonResponse(200, { id: 'col_members', name: 'members', type: 'auth', fields: [] })
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    await chooseAuthType(wrapper)

    await setCheckbox(wrapper, 'Allow sign-in with an emailed code', true)
    await setCheckbox(wrapper, 'Require a second factor', true)
    await setCheckbox(wrapper, 'Allow sign-in with an OAuth2 provider', true)
    await clickButton(wrapper, 'Add provider')

    const values: Array<[string, string]> = [
      ['#prov-name-0', 'github'],
      ['#prov-client-0', 'client-123'],
      ['#prov-env-0', 'GITHUB_CLIENT_SECRET'],
      ['#prov-auth-0', 'https://github.com/login/oauth/authorize'],
      ['#prov-token-0', 'https://github.com/login/oauth/access_token'],
      ['#prov-user-0', 'https://api.github.com/user'],
      ['#prov-scopes-0', 'read:user user:email'],
    ]
    for (const [selector, value] of values) {
      const input = wrapper.get(selector)
      await input.setValue(value)
    }

    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(posted.length, 1)
    const body = posted[0]
    assert.deepEqual(body.otp, { enabled: true, duration: 180, length: 8 })
    assert.deepEqual(body.mfa, { enabled: true, duration: 600, rule: '' })
    assert.deepEqual(body.passwordAuth, { enabled: true, identityFields: ['email'] })
    const oauth2 = body.oauth2 as OAuth2Payload
    assert.equal(oauth2.enabled, true)
    assert.deepEqual(oauth2.providers[0].scopes, ['read:user', 'user:email'])
    assert.equal(oauth2.providers[0].clientSecretEnv, 'GITHUB_CLIENT_SECRET')
    assert.equal('clientSecret' in oauth2.providers[0], false)
  })

  it('blocks saving MFA with fewer than two methods and explains why', async () => {
    let posts = 0
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      if (path === '/api/collections' && method === 'POST') {
        posts += 1
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    await chooseAuthType(wrapper)
    await setCheckbox(wrapper, 'Require a second factor', true)
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()
    assert.equal(posts, 0)
    assert.match(wrapper.text(), /MFA requires at least 2 auth methods/)
  })

  it('shows server errors on the matching provider field', async () => {
    editorApi((path, method) => {
      if (path === '/api/collections' && method === 'GET') {
        return listResponse([])
      }
      if (path === '/api/collections' && method === 'POST') {
        return jsonResponse(400, {
          status: 400,
          message: 'Failed to create collection.',
          data: {
            'oauth2.providers.0.tokenURL': {
              code: 'validation_invalid',
              message: 'must use http or https',
            },
          },
        })
      }
      return undefined
    })
    const { wrapper } = await mountEditorAt('/collections/new')
    await chooseAuthType(wrapper)
    await setCheckbox(wrapper, 'Allow sign-in with an OAuth2 provider', true)
    await clickButton(wrapper, 'Add provider')
    const values: Array<[string, string]> = [
      ['#prov-name-0', 'okta'],
      ['#prov-client-0', 'id'],
      ['#prov-env-0', 'OKTA_SECRET'],
      ['#prov-auth-0', 'https://okta.example/authorize'],
      ['#prov-token-0', 'https://okta.example/token'],
      ['#prov-user-0', 'https://okta.example/userinfo'],
    ]
    for (const [selector, value] of values) {
      const input = wrapper.get(selector)
      await input.setValue(value)
    }
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()
    assert.match(wrapper.text(), /must use http or https/)
  })
})
