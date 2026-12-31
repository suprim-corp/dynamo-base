import { apiRequest } from './api'
import { applyAuthResponse, type AdminRecord, type AuthResponse } from './auth'

export async function requestLoginOTP(email: string): Promise<string> {
  const result = await apiRequest<{ otpId: string }>(
    '/collections/_superusers/request-otp',
    {
      method: 'POST',
      body: { email: email.trim() },
      skipAuth: true,
      skipUnauthorizedHandler: true,
    },
  )
  if (typeof result.otpId !== 'string' || result.otpId === '') {
    throw new Error('The server did not return an OTP challenge.')
  }
  return result.otpId
}

export async function completeMFAWithOTP(
  mfaId: string,
  otpId: string,
  code: string,
): Promise<AdminRecord> {
  const result = await apiRequest<AuthResponse>(
    '/collections/_superusers/auth-with-otp',
    {
      method: 'POST',
      body: { mfaId, otpId, password: code.trim() },
      skipAuth: true,
      skipUnauthorizedHandler: true,
    },
  )
  return applyAuthResponse(result)
}

export async function completeMFAWithTOTP(mfaId: string, code: string): Promise<AdminRecord> {
  const result = await apiRequest<AuthResponse>(
    '/collections/_superusers/auth-with-totp',
    {
      method: 'POST',
      body: { mfaId, code: code.trim() },
      skipAuth: true,
      skipUnauthorizedHandler: true,
    },
  )
  return applyAuthResponse(result)
}
