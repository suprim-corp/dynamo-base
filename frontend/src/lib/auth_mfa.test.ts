import assert from 'node:assert/strict'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import { ApiError } from './api'
import { AUTH_STORAGE_KEY, authState, clearSession } from './auth'
import { completeMFAWithOTP, completeMFAWithTOTP, requestLoginOTP } from './auth_mfa'

function base64Url(value: string): string {
  return btoa(value)
    .replace(/\+/g, '-')
    .replace(/\//g, '_')
    .replace(/=+$/, '')
}

function makeToken(expSeconds: number): string {
  const header = base64Url(JSON.stringify({ alg: 'HS256', typ: 'JWT' }))
  const payload = base64Url(JSON.stringify({ id: 'su_1', type: 'auth', exp: expSeconds }))
  return `${header}.${payload}.signature`
}

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

beforeEach(() => {
  localStorage.clear()
  clearSession()
})

afterEach(() => {
  vi.unstubAllGlobals()
})

describe('MFA helpers', () => {
  it('requests an OTP for the superuser email', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(jsonResponse(200, { otpId: 'otp_1' }))
    vi.stubGlobal('fetch', fetchMock)

    const otpId = await requestLoginOTP(' admin@example.com ')

    assert.equal(otpId, 'otp_1')
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(url, '/api/collections/_superusers/request-otp')
    const body = JSON.parse(String(init.body))
    assert.deepEqual(body, { email: 'admin@example.com' })
  })

  it('completes OTP MFA and stores the session', async () => {
    const token = makeToken(Math.floor(Date.now() / 1000) + 3600)
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const record = await completeMFAWithOTP('mfa_1', 'otp_1', '12345678 ')

    assert.equal(record.id, 'su_1')
    assert.equal(authState.token, token)
    assert.ok(localStorage.getItem(AUTH_STORAGE_KEY) !== null)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(url, '/api/collections/_superusers/auth-with-otp')
    const body = JSON.parse(String(init.body))
    assert.deepEqual(body, { mfaId: 'mfa_1', otpId: 'otp_1', password: '12345678' })
  })

  it('completes TOTP MFA and stores the session', async () => {
    const token = makeToken(Math.floor(Date.now() / 1000) + 3600)
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const record = await completeMFAWithTOTP('mfa_1', ' 123456 ')

    assert.equal(record.email, 'admin@example.com')
    assert.equal(authState.token, token)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(url, '/api/collections/_superusers/auth-with-totp')
    const body = JSON.parse(String(init.body))
    assert.deepEqual(body, { mfaId: 'mfa_1', code: '123456' })
  })

  it('leaves the session untouched when verification fails', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(400, { status: 400, message: 'Invalid TOTP code.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)

    await assert.rejects(completeMFAWithTOTP('mfa_1', '000000'), ApiError)
    assert.equal(authState.token, null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
  })
})
