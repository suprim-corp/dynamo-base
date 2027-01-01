export interface OAuth2Preset {
  displayName: string
  authURL: string
  tokenURL: string
  userInfoURL: string
  scopes: string[]
}

// Mirrors defaultOAuth2Provider in internal/core/oauth2_config.go: the server fills
// these values in when a stored provider leaves them empty, so the editor must show
// them as the effective configuration instead of treating them as blanks.
const PRESETS: Record<string, OAuth2Preset> = {
  google: {
    displayName: 'Google',
    authURL: 'https://accounts.google.com/o/oauth2/v2/auth',
    tokenURL: 'https://oauth2.googleapis.com/token',
    userInfoURL: 'https://www.googleapis.com/oauth2/v3/userinfo',
    scopes: [
      'https://www.googleapis.com/auth/userinfo.profile',
      'https://www.googleapis.com/auth/userinfo.email',
    ],
  },
  github: {
    displayName: 'GitHub',
    authURL: 'https://github.com/login/oauth/authorize',
    tokenURL: 'https://github.com/login/oauth/access_token',
    userInfoURL: 'https://api.github.com/user',
    scopes: ['read:user', 'user:email'],
  },
}

const OIDC_SCOPES = ['openid', 'email', 'profile']
const OIDC_NAMES = ['oidc', 'oidc2', 'oidc3']

export function oauth2Preset(name: string): OAuth2Preset {
  const trimmed = name.trim()
  const key = trimmed.toLowerCase()
  const known = PRESETS[key]
  if (known) {
    return known
  }
  const scopes = OIDC_NAMES.includes(key) ? OIDC_SCOPES : []
  return { displayName: trimmed, authURL: '', tokenURL: '', userInfoURL: '', scopes }
}
