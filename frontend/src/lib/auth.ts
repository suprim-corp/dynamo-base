import { reactive } from 'vue'
import { ApiError, apiRequest } from './api'

export interface AdminRecord {
  id: string
  email?: string
  verified?: boolean
  [key: string]: unknown
}

interface StoredSession {
  token: string
  record: AdminRecord
}

export type AuthResponse = {
  token: string
  record: AdminRecord
}

type AuthenticatedLogin = {
  status: 'authenticated'
  record: AdminRecord
}

type MfaLogin = {
  status: 'mfa'
  mfaId: string
}

export type LoginResult = AuthenticatedLogin | MfaLogin

export const authState = reactive<{
  token: string | null
  record: AdminRecord | null
  expiresAt: number | null
}>({
  token: null,
  record: null,
  expiresAt: null,
})

export const AUTH_STORAGE_KEY = 'dynamobase_admin_auth'

function storage(): Storage | null {
  try {
    return window.localStorage
  } catch {
    return null
  }
}

function decodeExpiry(token: string): number {
  const parts = token.split('.')
  if (parts.length !== 3) {
    return 0
  }
  try {
    const normalized = parts[1]
      .replace(/-/g, '+')
      .replace(/_/g, '/')
    const padded = normalized + '='.repeat((4 - (normalized.length % 4)) % 4)
    const claims = JSON.parse(atob(padded)) as { exp?: unknown }
    return typeof claims.exp === 'number' && Number.isFinite(claims.exp) ? claims.exp * 1000 : 0
  } catch {
    return 0
  }
}

function isStoredSession(value: unknown): value is StoredSession {
  if (!value || typeof value !== 'object') {
    return false
  }
  const session = value as Record<string, unknown>
  if (typeof session.token !== 'string' || session.token === '') {
    return false
  }
  const record = session.record
  return Boolean(record) && typeof record === 'object' && typeof (record as AdminRecord).id === 'string'
}

export function isSessionValid(now = Date.now()): boolean {
  return Boolean(authState.token) && Boolean(authState.expiresAt) && (authState.expiresAt as number) > now
}

function setSession(token: string, record: AdminRecord): void {
  const expiresAt = decodeExpiry(token)
  authState.token = token
  authState.record = record
  authState.expiresAt = expiresAt > 0 ? expiresAt : null
  const store = storage()
  store?.setItem(AUTH_STORAGE_KEY, JSON.stringify({ token, record }))
}

// Validates the JWT shape, applies the session and returns the record.
export function applyAuthResponse(result: AuthResponse): AdminRecord {
  if (decodeExpiry(result.token) === 0) {
    throw new Error('The server returned an invalid session token.')
  }
  setSession(result.token, result.record)
  return result.record
}

export function clearSession(): void {
  authState.token = null
  authState.record = null
  authState.expiresAt = null
  const store = storage()
  store?.removeItem(AUTH_STORAGE_KEY)
}

export function readStoredSession(): StoredSession | null {
  const store = storage()
  if (!store) {
    return null
  }
  const raw = store.getItem(AUTH_STORAGE_KEY)
  if (!raw) {
    return null
  }
  try {
    const parsed: unknown = JSON.parse(raw)
    if (!isStoredSession(parsed)) {
      store.removeItem(AUTH_STORAGE_KEY)
      return null
    }
    return parsed
  } catch {
    store.removeItem(AUTH_STORAGE_KEY)
    return null
  }
}

export async function login(identity: string, password: string): Promise<LoginResult> {
  try {
    const result = await apiRequest<AuthResponse>(
      '/collections/_superusers/auth-with-password',
      {
        method: 'POST',
        body: { identity: identity.trim(), password },
        skipAuth: true,
        skipUnauthorizedHandler: true,
      },
    )
    return { status: 'authenticated', record: applyAuthResponse(result) }
  } catch (error) {
    if (error instanceof ApiError && error.status === 401) {
      const mfaId = error.data.mfaId
      if (typeof mfaId === 'string' && mfaId !== '') {
        return { status: 'mfa', mfaId }
      }
    }
    throw error
  }
}

function isSessionRejection(status: number): boolean {
  return status === 400 || status === 401 || status === 403 || status === 404
}

export async function restoreSession(): Promise<boolean> {
  const stored = readStoredSession()
  if (!stored) {
    clearSession()
    return false
  }
  const expiresAt = decodeExpiry(stored.token)
  try {
    const result = await apiRequest<AuthResponse>(
      '/collections/_superusers/auth-refresh',
      {
        method: 'POST',
        skipAuth: true,
        skipUnauthorizedHandler: true,
        headers: { Authorization: stored.token },
      },
    )
    if (decodeExpiry(result.token) === 0) {
      clearSession()
      return false
    }
    setSession(result.token, result.record)
    return true
  } catch (error) {
    if (error instanceof ApiError && isSessionRejection(error.status)) {
      clearSession()
      return false
    }
    if (expiresAt > 0 && expiresAt > Date.now()) {
      authState.token = stored.token
      authState.record = stored.record
      authState.expiresAt = expiresAt
      return true
    }
    return false
  }
}

export function logout(): void {
  clearSession()
}

let expiryTimer: number | undefined

export function scheduleExpiry(onExpire: () => void): void {
  if (expiryTimer !== undefined) {
    window.clearTimeout(expiryTimer)
    expiryTimer = undefined
  }
  if (!authState.token || !authState.expiresAt) {
    return
  }
  const delay = authState.expiresAt - Date.now()
  if (delay <= 0) {
    onExpire()
    return
  }
  expiryTimer = window.setTimeout(onExpire, Math.min(delay, 2_147_483_647))
}
