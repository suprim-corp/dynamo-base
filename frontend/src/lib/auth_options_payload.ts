import {
  DEFAULT_MFA_DURATION,
  DEFAULT_OTP_DURATION,
  DEFAULT_OTP_LENGTH,
  splitWords,
  type AuthOptionsState,
  type OAuth2ProviderState,
} from './auth_options'
import { oauth2Preset } from './oauth2_presets'

export type AuthOptionErrors = Record<string, string>

const MIN_DURATION = 10
const MAX_DURATION = 86400
const MIN_OTP_LENGTH = 4
const MAX_OTP_LENGTH = 10
const PROVIDER_NAME = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/
const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/
const URL_ERROR = 'Enter an absolute http(s) URL.'

function wholeNumber(raw: string): number | null {
  const value = raw.trim()
  if (!/^\d+$/.test(value)) {
    return null
  }
  const parsed = Number(value)
  return Number.isSafeInteger(parsed) ? parsed : null
}

function isHTTPURL(raw: string): boolean {
  try {
    const parsed = new URL(raw)
    const isHTTP = parsed.protocol === 'http:' || parsed.protocol === 'https:'
    return isHTTP && parsed.username === ''
  } catch {
    return false
  }
}

function validateProviderName(
  name: string,
  prefix: string,
  errors: AuthOptionErrors,
  seen: string[],
): void {
  if (name === '') {
    errors[`${prefix}.name`] = 'Enter a provider name.'
  } else if (!PROVIDER_NAME.test(name)) {
    errors[`${prefix}.name`] = 'Use letters, numbers, dashes and underscores.'
  } else if (seen.includes(name)) {
    errors[`${prefix}.name`] = 'This provider is already registered.'
  }
  seen.push(name)
}

function validateProviderURLs(
  provider: OAuth2ProviderState,
  prefix: string,
  errors: AuthOptionErrors,
): void {
  const preset = oauth2Preset(provider.name)
  const urls: Array<[string, string, string]> = [
    ['authURL', provider.authURL, preset.authURL],
    ['tokenURL', provider.tokenURL, preset.tokenURL],
    ['userInfoURL', provider.userInfoURL, preset.userInfoURL],
  ]
  for (const [key, value, fallback] of urls) {
    const trimmed = value.trim()
    const usesDefault = trimmed === '' && fallback !== ''
    if (!usesDefault && !isHTTPURL(trimmed)) {
      errors[`${prefix}.${key}`] = URL_ERROR
    }
  }
}

// Mirrors the server: name and uniqueness are always checked, while credentials and
// endpoints only matter once OAuth2 is enabled.
function validateProvider(
  provider: OAuth2ProviderState,
  index: number,
  errors: AuthOptionErrors,
  seen: string[],
  enabled: boolean,
): void {
  const prefix = `oauth2.providers.${index}`
  validateProviderName(provider.name.trim(), prefix, errors, seen)
  if (!enabled) {
    return
  }
  if (provider.clientId.trim() === '') {
    errors[`${prefix}.clientId`] = 'Enter the client ID.'
  }
  const env = provider.clientSecretEnv.trim()
  if (env === '') {
    errors[`${prefix}.clientSecretEnv`] = 'Enter the environment variable that holds the secret.'
  } else if (!ENV_NAME.test(env)) {
    errors[`${prefix}.clientSecretEnv`] = 'Enter a valid environment variable name.'
  }
  validateProviderURLs(provider, prefix, errors)
}

function validateDuration(raw: string, key: string, errors: AuthOptionErrors): void {
  const parsed = wholeNumber(raw)
  if (parsed === null || parsed < MIN_DURATION || parsed > MAX_DURATION) {
    errors[key] = `Enter whole seconds between ${MIN_DURATION} and ${MAX_DURATION}.`
  }
}

export function enabledMethodCount(state: AuthOptionsState): number {
  let count = 0
  if (state.passwordEnabled) {
    count += 1
  }
  if (state.otpEnabled) {
    count += 1
  }
  if (state.oauth2Enabled) {
    count += 1
  }
  return count
}

export function validateAuthOptions(
  state: AuthOptionsState,
  includeOAuth2 = true,
): AuthOptionErrors {
  const errors: AuthOptionErrors = {}
  if (state.passwordEnabled && splitWords(state.identityFields).length === 0) {
    errors['passwordAuth.identityFields'] = 'Enter at least one identity field.'
  }
  if (state.otpEnabled) {
    validateDuration(state.otpDuration, 'otp.duration', errors)
    const length = wholeNumber(state.otpLength)
    if (length === null || length < MIN_OTP_LENGTH || length > MAX_OTP_LENGTH) {
      errors['otp.length'] = `Enter a length between ${MIN_OTP_LENGTH} and ${MAX_OTP_LENGTH}.`
    }
  }
  if (state.mfaEnabled) {
    validateDuration(state.mfaDuration, 'mfa.duration', errors)
    if (enabledMethodCount(state) < 2) {
      errors['mfa.enabled'] = 'MFA requires at least 2 auth methods to be enabled.'
    }
  }
  if (!includeOAuth2) {
    return errors
  }
  if (state.oauth2Enabled && state.providers.length === 0) {
    errors['oauth2.providers'] = 'Add at least one provider to enable OAuth2.'
  }
  const seen: string[] = []
  state.providers.forEach((provider, index) => {
    validateProvider(provider, index, errors, seen, state.oauth2Enabled)
  })
  return errors
}

// Blank URLs are sent as empty strings. Scopes map to the server's three states:
// a list is sent as is, "no scopes" is an explicit empty list that disables the preset,
// and blank scopes are omitted (or nulled when stored scopes were cleared) so the
// server keeps applying its built-in defaults.
function providerPayload(provider: OAuth2ProviderState): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    name: provider.name.trim(),
    displayName: provider.displayName.trim(),
    clientId: provider.clientId.trim(),
    clientSecretEnv: provider.clientSecretEnv.trim(),
    authURL: provider.authURL.trim(),
    tokenURL: provider.tokenURL.trim(),
    userInfoURL: provider.userInfoURL.trim(),
    pkce: provider.pkce,
  }
  const scopes = splitWords(provider.scopes)
  if (scopes.length > 0) {
    payload.scopes = scopes
  } else if (provider.noScopes) {
    payload.scopes = []
  } else if (provider.hadScopes) {
    payload.scopes = null
  }
  return payload
}

export function authOptionsPayload(
  state: AuthOptionsState,
  includeOAuth2 = true,
): Record<string, unknown> {
  const payload: Record<string, unknown> = {
    passwordAuth: {
      enabled: state.passwordEnabled,
      identityFields: splitWords(state.identityFields),
    },
    otp: {
      enabled: state.otpEnabled,
      duration: wholeNumber(state.otpDuration) ?? DEFAULT_OTP_DURATION,
      length: wholeNumber(state.otpLength) ?? DEFAULT_OTP_LENGTH,
    },
    mfa: {
      enabled: state.mfaEnabled,
      duration: wholeNumber(state.mfaDuration) ?? DEFAULT_MFA_DURATION,
      rule: state.mfaRule.trim(),
    },
  }
  if (includeOAuth2) {
    payload.oauth2 = {
      enabled: state.oauth2Enabled,
      providers: state.providers.map(providerPayload),
    }
  }
  return payload
}
