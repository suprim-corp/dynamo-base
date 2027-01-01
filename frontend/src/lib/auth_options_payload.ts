import {
  DEFAULT_MFA_DURATION,
  DEFAULT_OTP_DURATION,
  DEFAULT_OTP_LENGTH,
  splitWords,
  type AuthOptionsState,
  type OAuth2ProviderState,
} from './auth_options'

export type AuthOptionErrors = Record<string, string>

const MIN_DURATION = 10
const MAX_DURATION = 86400
const MIN_OTP_LENGTH = 4
const MAX_OTP_LENGTH = 10
const PROVIDER_NAME = /^[a-zA-Z0-9][a-zA-Z0-9_-]{0,63}$/
const ENV_NAME = /^[A-Za-z_][A-Za-z0-9_]*$/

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

function validateProvider(
  provider: OAuth2ProviderState,
  index: number,
  errors: AuthOptionErrors,
  seen: string[],
): void {
  const prefix = `oauth2.providers.${index}`
  const name = provider.name.trim()
  if (name === '') {
    errors[`${prefix}.name`] = 'Enter a provider name.'
  } else if (!PROVIDER_NAME.test(name)) {
    errors[`${prefix}.name`] = 'Use letters, numbers, dashes and underscores.'
  } else if (seen.includes(name)) {
    errors[`${prefix}.name`] = 'This provider is already registered.'
  }
  seen.push(name)
  if (provider.clientId.trim() === '') {
    errors[`${prefix}.clientId`] = 'Enter the client ID.'
  }
  const env = provider.clientSecretEnv.trim()
  if (env === '') {
    errors[`${prefix}.clientSecretEnv`] = 'Enter the environment variable that holds the secret.'
  } else if (!ENV_NAME.test(env)) {
    errors[`${prefix}.clientSecretEnv`] = 'Enter a valid environment variable name.'
  }
  const urls: Array<[string, string]> = [
    ['authURL', provider.authURL],
    ['tokenURL', provider.tokenURL],
    ['userInfoURL', provider.userInfoURL],
  ]
  for (const [key, value] of urls) {
    if (!isHTTPURL(value.trim())) {
      errors[`${prefix}.${key}`] = 'Enter an absolute http(s) URL.'
    }
  }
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

export function validateAuthOptions(state: AuthOptionsState): AuthOptionErrors {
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
  if (state.oauth2Enabled && state.providers.length === 0) {
    errors['oauth2.providers'] = 'Add at least one provider to enable OAuth2.'
  }
  const seen: string[] = []
  state.providers.forEach((provider, index) => {
    validateProvider(provider, index, errors, seen)
  })
  return errors
}

export function authOptionsPayload(state: AuthOptionsState): Record<string, unknown> {
  return {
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
    oauth2: {
      enabled: state.oauth2Enabled,
      providers: state.providers.map((provider) => ({
        name: provider.name.trim(),
        displayName: provider.displayName.trim(),
        clientId: provider.clientId.trim(),
        clientSecretEnv: provider.clientSecretEnv.trim(),
        authURL: provider.authURL.trim(),
        tokenURL: provider.tokenURL.trim(),
        userInfoURL: provider.userInfoURL.trim(),
        scopes: splitWords(provider.scopes),
        pkce: provider.pkce,
      })),
    },
  }
}
