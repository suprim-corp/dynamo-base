import assert from 'node:assert/strict'
import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { authState, clearSession } from '../lib/auth'
import MfaChallenge from './MfaChallenge.vue'

type MockReply = {
  status: number
  body: unknown
}

function base64Url(value: string): string {
  return btoa(value)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '')
}

function makeToken(): string {
  const header = base64Url(JSON.stringify({ alg: 'HS256', typ: 'JWT' }))
  const payload = base64Url(JSON.stringify({ id: 'su_1', exp: Math.floor(Date.now() / 1000) + 3600 }))
  return `${header}.${payload}.signature`
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

function mockFetch(replies: Record<string, MockReply>) {
  const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
    const url = String(input)
    const path = url.split('?')[0]
    const reply = replies[path] ?? { status: 404, body: { message: 'Not found.', data: {} } }
    return Promise.resolve(jsonResponse(reply.status, reply.body))
  })
  vi.stubGlobal('fetch', fetchMock)
  return fetchMock
}

const METHODS = '/api/collections/_superusers/auth-methods'

beforeEach(() => {
  localStorage.clear()
  clearSession()
})

afterEach(() => {
  vi.unstubAllGlobals()
  clearSession()
})

describe('MfaChallenge', () => {
  it('verifies a TOTP code and emits verified', async () => {
    const token = makeToken()
    mockFetch({
      [METHODS]: { status: 200, body: { otp: { enabled: true }, totp: { enabled: true } } },
      '/api/collections/_superusers/auth-with-totp': {
        status: 200,
        body: { token, record: { id: 'su_1', email: 'admin@example.com' } },
      },
    })
    const wrapper = mount(MfaChallenge, {
      props: { mfaId: 'mfa_1', email: 'admin@example.com' },
    })
    await flushPromises()

    const code = wrapper.get('#totp-code')
    await code.setValue('123456')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(wrapper.emitted('verified')?.length, 1)
    assert.equal(authState.token, token)
  })

  it('requests an email OTP and verifies it', async () => {
    const token = makeToken()
    const fetchMock = mockFetch({
      [METHODS]: { status: 200, body: { otp: { enabled: true }, totp: { enabled: true } } },
      '/api/collections/_superusers/request-otp': { status: 200, body: { otpId: 'otp_1' } },
      '/api/collections/_superusers/auth-with-otp': {
        status: 200,
        body: { token, record: { id: 'su_1', email: 'admin@example.com' } },
      },
    })
    const wrapper = mount(MfaChallenge, {
      props: { mfaId: 'mfa_1', email: 'admin@example.com' },
    })
    await flushPromises()

    const otpRadio = wrapper.get('input[value="otp"]')
    await otpRadio.setValue(true)
    const buttons = wrapper.findAll('button')
    const send = buttons.find((button) => {
      const text = button.text()
      return text.includes('Send email code')
    })
    assert.ok(send)
    await send.trigger('click')
    await flushPromises()

    const code = wrapper.get('#otp-code')
    await code.setValue('87654321')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(wrapper.emitted('verified')?.length, 1)
    assert.equal(authState.token, token)
    const calls = fetchMock.mock.calls
    const otpCall = calls.find(
      (call) => String(call[0]) === '/api/collections/_superusers/auth-with-otp',
    )
    assert.ok(otpCall)
    const init = otpCall[1]
    assert.ok(init)
    const body = JSON.parse(String(init.body))
    assert.deepEqual(body, { mfaId: 'mfa_1', otpId: 'otp_1', password: '87654321' })
  })

  it('resends an email code and verifies the latest challenge', async () => {
    const token = makeToken()
    let otpRequests = 0
    const fetchMock = vi.fn((input: RequestInfo | URL, _init?: RequestInit) => {
      const url = String(input)
      const path = url.split('?')[0]
      if (path === METHODS) {
        return Promise.resolve(jsonResponse(200, { otp: { enabled: true }, totp: { enabled: true } }))
      }
      if (path === '/api/collections/_superusers/request-otp') {
        otpRequests += 1
        return Promise.resolve(jsonResponse(200, { otpId: `otp_${otpRequests}` }))
      }
      if (path === '/api/collections/_superusers/auth-with-otp') {
        return Promise.resolve(
          jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
        )
      }
      return Promise.resolve(jsonResponse(404, { status: 404, message: 'Not found.', data: {} }))
    })
    vi.stubGlobal('fetch', fetchMock)
    const wrapper = mount(MfaChallenge, {
      props: { mfaId: 'mfa_1', email: 'admin@example.com' },
    })
    await flushPromises()

    const otpRadio = wrapper.get('input[value="otp"]')
    await otpRadio.setValue(true)
    let buttons = wrapper.findAll('button')
    const send = buttons.find((button) => {
      const text = button.text()
      return text.includes('Send email code')
    })
    assert.ok(send)
    await send.trigger('click')
    await flushPromises()
    assert.equal(otpRequests, 1)

    buttons = wrapper.findAll('button')
    const resend = buttons.find((button) => {
      const text = button.text()
      return text.includes('Resend email code')
    })
    assert.ok(resend)
    await resend.trigger('click')
    await flushPromises()
    assert.equal(otpRequests, 2)

    const code = wrapper.get('#otp-code')
    await code.setValue('12345678')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    assert.equal(wrapper.emitted('verified')?.length, 1)
    const calls = fetchMock.mock.calls
    const otpCall = calls.find(
      (call) => String(call[0]) === '/api/collections/_superusers/auth-with-otp',
    )
    assert.ok(otpCall)
    const init = otpCall[1]
    assert.ok(init)
    const body = JSON.parse(String(init.body))
    assert.equal(body.otpId, 'otp_2')
  })

  it('requires a code before verifying', async () => {
    const fetchMock = mockFetch({
      [METHODS]: { status: 200, body: { otp: { enabled: false }, totp: { enabled: true } } },
    })
    const wrapper = mount(MfaChallenge, {
      props: { mfaId: 'mfa_1', email: 'admin@example.com' },
    })
    await flushPromises()

    const form = wrapper.get('form')
    await form.trigger('submit')

    assert.match(wrapper.text(), /Enter the code from your authenticator app\./)
    assert.equal(fetchMock.mock.calls.length, 1)
  })

  it('shows the server error when the code is rejected', async () => {
    mockFetch({
      [METHODS]: { status: 200, body: { otp: { enabled: false }, totp: { enabled: true } } },
      '/api/collections/_superusers/auth-with-totp': {
        status: 400,
        body: { status: 400, message: 'Invalid TOTP code.', data: {} },
      },
    })
    const wrapper = mount(MfaChallenge, {
      props: { mfaId: 'mfa_1', email: 'admin@example.com' },
    })
    await flushPromises()

    const code = wrapper.get('#totp-code')
    await code.setValue('000000')
    const form = wrapper.get('form')
    await form.trigger('submit')
    await flushPromises()

    const alert = wrapper.get('[role="alert"]')
    assert.equal(alert.text(), 'Invalid TOTP code.')
    assert.equal(wrapper.emitted('verified'), undefined)
  })
})
