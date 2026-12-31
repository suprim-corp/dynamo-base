import assert from 'node:assert/strict'
import { afterEach, describe, it, vi } from 'vitest'
import { ApiError, apiRequest, configureApi, fieldErrors } from './api'

function jsonResponse(status: number, body: unknown): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { 'Content-Type': 'application/json' },
  })
}

afterEach(() => {
  vi.unstubAllGlobals()
  configureApi({ getToken: () => null, onUnauthorized: null })
})

describe('apiRequest', () => {
  it('sends the auth token, query parameters and parses JSON', async () => {
    configureApi({ getToken: () => 'session-token' })
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(jsonResponse(200, { items: [1] }))
    vi.stubGlobal('fetch', fetchMock)

    const result = await apiRequest<{ items: number[] }>('/collections', {
      query: { filter: 'name = "posts"', perPage: 10, unused: undefined },
    })

    assert.deepEqual(result, { items: [1] })
    assert.equal(fetchMock.mock.calls.length, 1)
    const [url, init] = fetchMock.mock.calls[0] as [string, RequestInit]
    assert.equal(url, '/api/collections?filter=name+%3D+%22posts%22&perPage=10')
    const headers = init.headers as Record<string, string>
    assert.equal(headers.Authorization, 'session-token')
    assert.equal(headers.Accept, 'application/json')
  })

  it('maps validation errors into field messages', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(400, {
        status: 400,
        message: 'An error occurred while validating the submitted data.',
        data: { email: { code: 'validation_invalid', message: 'Must be a valid email.' } },
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    let error: unknown
    try {
      await apiRequest('/collections/users/records', { method: 'POST' })
    } catch (err) {
      error = err
    }

    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 400)
    assert.deepEqual(fieldErrors(error), { email: 'Must be a valid email.' })
  })

  it('notifies the unauthorized handler on 401 unless skipped', async () => {
    const onUnauthorized = vi.fn()
    configureApi({ getToken: () => 'expired', onUnauthorized })
    const fetchMock = vi.fn()
    fetchMock.mockImplementation(() =>
      Promise.resolve(jsonResponse(401, { status: 401, message: 'Unauthorized.', data: {} })),
    )
    vi.stubGlobal('fetch', fetchMock)

    await assert.rejects(apiRequest('/settings'), ApiError)
    assert.equal(onUnauthorized.mock.calls.length, 1)

    await assert.rejects(apiRequest('/settings', { skipUnauthorizedHandler: true }), ApiError)
    assert.equal(onUnauthorized.mock.calls.length, 1)
  })

  it('treats 403 as a session rejection and keeps bare error fields', async () => {
    const onUnauthorized = vi.fn()
    configureApi({ getToken: () => 'token', onUnauthorized })
    const fetchMock = vi.fn()
    fetchMock.mockResolvedValue(
      jsonResponse(403, {
        status: 403,
        message: 'Only superusers can access this resource.',
        data: {},
      }),
    )
    vi.stubGlobal('fetch', fetchMock)

    await assert.rejects(apiRequest('/settings'), ApiError)
    assert.equal(onUnauthorized.mock.calls.length, 1)

    fetchMock.mockResolvedValue(jsonResponse(401, { mfaId: 'mfa_123' }))
    let mfaError: unknown
    try {
      await apiRequest('/collections/_superusers/auth-with-password', {
        method: 'POST',
        skipUnauthorizedHandler: true,
      })
    } catch (err) {
      mfaError = err
    }
    assert.ok(mfaError instanceof ApiError)
    assert.equal(mfaError.status, 401)
    assert.equal(mfaError.data.mfaId, 'mfa_123')
  })

  it('returns a connection error when fetch rejects', async () => {
    const fetchMock = vi.fn()
    fetchMock.mockRejectedValue(new TypeError('Failed to fetch'))
    vi.stubGlobal('fetch', fetchMock)

    let error: unknown
    try {
      await apiRequest('/health')
    } catch (err) {
      error = err
    }

    assert.ok(error instanceof ApiError)
    assert.equal(error.status, 0)
    assert.match(error.message, /Unable to reach the server/)
  })
})
