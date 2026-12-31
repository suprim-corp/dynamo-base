import assert from 'node:assert/strict'
import { afterEach, beforeEach, describe, it, vi } from 'vitest'
import {
  AUTH_STORAGE_KEY,
  authState,
  clearSession,
  isSessionValid,
  login,
  logout,
  readStoredSession,
  restoreSession,
} from './auth'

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

describe('auth session', () => {
  it('persists a login session with the decoded expiry', async () => {
    const exp = Math.floor(Date.now() / 1000) + 3600
    const token = makeToken(exp)
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)

    const result = await login(' admin@example.com ', 'secret')

    if (result.status !== 'authenticated') {
      assert.fail('expected an authenticated login result')
    }
    assert.equal(result.record.email, 'admin@example.com')
    assert.equal(authState.token, token)
    assert.equal(authState.expiresAt, exp * 1000)
    assert.equal(isSessionValid(), true)
    const raw = localStorage.getItem(AUTH_STORAGE_KEY) ?? '{}'
    const stored = JSON.parse(raw)
    assert.equal(stored.token, token)
    const init = fetchMock.mock.calls[0][1] as RequestInit
    const body = JSON.parse(String(init.body))
    assert.deepEqual(body, { identity: 'admin@example.com', password: 'secret' })
  })

  it('returns an MFA challenge instead of a session when a second factor is required', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(jsonResponse(401, { mfaId: 'mfa_123' }))
    vi.stubGlobal('fetch', fetchMock)

    const result = await login('admin@example.com', 'secret')

    assert.equal(result.status, 'mfa')
    if (result.status === 'mfa') {
      assert.equal(result.mfaId, 'mfa_123')
    }
    assert.equal(authState.token, null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
  })

  it('drops malformed stored sessions but keeps expired tokens for refresh', () => {
    localStorage.setItem(AUTH_STORAGE_KEY, '{not json')
    assert.equal(readStoredSession(), null)

    localStorage.setItem(AUTH_STORAGE_KEY, JSON.stringify({ token: 'abc', record: {} }))
    assert.equal(readStoredSession(), null)

    const expired = makeToken(Math.floor(Date.now() / 1000) - 60)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: expired, record: { id: 'su_1' } }),
    )
    const stored = readStoredSession()
    assert.ok(stored)
    assert.equal(stored.token, expired)
  })

  it('refreshes a stored expired token with the server before dropping it', async () => {
    const expired = makeToken(Math.floor(Date.now() / 1000) - 60)
    const rotated = makeToken(Math.floor(Date.now() / 1000) + 7200)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: expired, record: { id: 'su_1', email: 'old@example.com' } }),
    )
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(200, { token: rotated, record: { id: 'su_1', email: 'new@example.com' } }),
    )
    vi.stubGlobal('fetch', fetchMock)

    assert.equal(await restoreSession(), true)
    assert.equal(authState.token, rotated)
    assert.equal(authState.record?.email, 'new@example.com')
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(url, '/api/collections/_superusers/auth-refresh')
    const headers = init.headers as Record<string, string>
    assert.equal(headers.Authorization, expired)
  })

  it('clears the session when refresh rejects the token', async () => {
    const current = makeToken(Math.floor(Date.now() / 1000) + 3600)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: current, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(404, { status: 404, message: 'Missing auth record context.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)

    assert.equal(await restoreSession(), false)
    assert.equal(authState.token, null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
  })

  it('keeps a locally valid session when refresh fails transiently', async () => {
    const current = makeToken(Math.floor(Date.now() / 1000) + 3600)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: current, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(503, { status: 503, message: 'Service unavailable.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)

    assert.equal(await restoreSession(), true)
    assert.equal(authState.token, current)
    assert.ok(localStorage.getItem(AUTH_STORAGE_KEY) !== null)
  })

  it('keeps an expired stored token on transient refresh failure without exposing expiry', async () => {
    const expired = makeToken(Math.floor(Date.now() / 1000) - 60)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: expired, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(503, { status: 503, message: 'Service unavailable.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)

    assert.equal(await restoreSession(), false)
    assert.equal(authState.token, null)
    assert.equal(authState.expiresAt, null)
    assert.ok(localStorage.getItem(AUTH_STORAGE_KEY) !== null)
  })

  it('clears state on logout', async () => {
    const token = makeToken(Math.floor(Date.now() / 1000) + 3600)
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(jsonResponse(200, { token, record: { id: 'su_1' } }))
    vi.stubGlobal('fetch', fetchMock)
    await login('admin@example.com', 'secret')

    logout()

    assert.equal(authState.token, null)
    assert.equal(authState.record, null)
    assert.equal(authState.expiresAt, null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
  })
})
