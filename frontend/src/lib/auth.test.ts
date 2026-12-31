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

    const record = await login(' admin@example.com ', 'secret')

    assert.equal(record.email, 'admin@example.com')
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

  it('drops malformed or expired stored sessions', () => {
    localStorage.setItem(AUTH_STORAGE_KEY, '{not json')
    assert.equal(readStoredSession(), null)

    localStorage.setItem(AUTH_STORAGE_KEY, JSON.stringify({ token: 'abc', record: { id: '1' } }))
    assert.equal(readStoredSession(), null)

    const expired = makeToken(Math.floor(Date.now() / 1000) - 60)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: expired, record: { id: 'su_1' } }),
    )
    assert.equal(readStoredSession(), null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
  })

  it('refreshes a stored session on restore', async () => {
    const current = makeToken(Math.floor(Date.now() / 1000) + 3600)
    const rotated = makeToken(Math.floor(Date.now() / 1000) + 7200)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: current, record: { id: 'su_1', email: 'old@example.com' } }),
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
    assert.equal(headers.Authorization, current)
  })

  it('clears the session when refresh rejects it', async () => {
    const current = makeToken(Math.floor(Date.now() / 1000) + 3600)
    localStorage.setItem(
      AUTH_STORAGE_KEY,
      JSON.stringify({ token: current, record: { id: 'su_1', email: 'admin@example.com' } }),
    )
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(401, { status: 401, message: 'Invalid token.', data: {} }),
    )
    vi.stubGlobal('fetch', fetchMock)

    assert.equal(await restoreSession(), false)
    assert.equal(authState.token, null)
    assert.equal(localStorage.getItem(AUTH_STORAGE_KEY), null)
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
