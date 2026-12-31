import assert from 'node:assert/strict'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { defineComponent } from 'vue'
import { createMemoryHistory, createRouter } from 'vue-router'
import { authState, clearSession } from '../lib/auth'
import LoginView from './LoginView.vue'

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function makeToken(): string {
  const encode = (value: unknown) =>
    btoa(JSON.stringify(value))
      .replace(/\+/g, '-')
      .replace(/\//g, '_')
      .replace(/=+$/, '')
  return `${encode({ alg: 'HS256' })}.${encode({ exp: Math.floor(Date.now() / 1000) + 3600 })}.sig`
}

const Stub = defineComponent({ template: '<div />' })

async function mountLogin(redirect?: string) {
  const router = createRouter({
    history: createMemoryHistory(),
    routes: [
      { path: '/login', name: 'login', component: LoginView },
      { path: '/', name: 'home', component: Stub },
      { path: '/landing', name: 'landing', component: Stub },
    ],
  })
  await router.push({ path: '/login', query: redirect ? { redirect } : {} })
  await router.isReady()
  const wrapper = mount(LoginView, { global: { plugins: [router] } })
  return { wrapper, router }
}

async function fillAndSubmit(wrapper: VueWrapper, identity: string, password: string) {
  const identityInput = wrapper.get('#identity')
  const passwordInput = wrapper.get('#password')
  const form = wrapper.get('form')
  await identityInput.setValue(identity)
  await passwordInput.setValue(password)
  await form.trigger('submit')
  await flushPromises()
}

beforeEach(() => {
  localStorage.clear()
  clearSession()
})

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

describe('LoginView', () => {
  it('validates empty fields without sending a request', async () => {
    const fetchMock = vi.fn()
    vi.stubGlobal('fetch', fetchMock)
    const { wrapper } = await mountLogin()

    const form = wrapper.get('form')
    await form.trigger('submit')

    assert.match(wrapper.text(), /Enter your email address\./)
    assert.match(wrapper.text(), /Enter your password\./)
    assert.equal(fetchMock.mock.calls.length, 0)
  })

  it('shows the server message on failed login', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(400, { status: 400, message: 'Failed to authenticate.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { wrapper, router } = await mountLogin()

    await fillAndSubmit(wrapper, 'admin@example.com', 'wrong-password')

    const alert = wrapper.get('[role="alert"]')
    assert.equal(alert.text(), 'Failed to authenticate.')
    assert.equal(router.currentRoute.value.name, 'login')
    assert.equal(authState.token, null)
  })

  it('stores the session and follows a safe redirect target', async () => {
    const token = makeToken()
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { wrapper, router } = await mountLogin('/landing?tab=recent')

    await fillAndSubmit(wrapper, 'admin@example.com', 'secret-password')

    assert.equal(authState.token, token)
    assert.equal(router.currentRoute.value.fullPath, '/landing?tab=recent')
  })

  it('switches to the two-factor step when the server requires MFA', async () => {
    const fetchMock = vi.fn((input: RequestInfo | URL) => {
      const url = String(input)
      const path = url.split('?')[0]
      if (path.endsWith('/auth-with-password')) {
        return Promise.resolve(jsonResponse(401, { mfaId: 'mfa_1' }))
      }
      if (path.endsWith('/auth-methods')) {
        return Promise.resolve(
          jsonResponse(200, { otp: { enabled: true }, totp: { enabled: true }, mfa: { enabled: true } }),
        )
      }
      return Promise.resolve(jsonResponse(404, { status: 404, message: 'Not found.', data: {} }))
    })
    vi.stubGlobal('fetch', fetchMock)
    const { wrapper } = await mountLogin()

    await fillAndSubmit(wrapper, 'admin@example.com', 'secret-password')
    await flushPromises()

    assert.match(wrapper.text(), /Two-factor authentication/)
    assert.equal(authState.token, null)
  })

  it('falls back to the overview for an external redirect target', async () => {
    const token = makeToken()
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)
    const { wrapper, router } = await mountLogin('https://evil.example/steal')

    await fillAndSubmit(wrapper, 'admin@example.com', 'secret-password')

    assert.equal(router.currentRoute.value.fullPath, '/')
  })
})
