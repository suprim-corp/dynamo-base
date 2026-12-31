const PROBE_ORIGIN = 'http://admin.invalid'

// Returns an internal router path safe for post-login navigation. Anything that
// could escape the admin origin resolves to the overview page instead.
export function safeRedirect(raw: unknown): string {
  if (typeof raw !== 'string' || raw === '') {
    return '/'
  }
  if (!raw.startsWith('/') || raw.startsWith('//') || raw.includes('\\')) {
    return '/'
  }
  if (/[\u0000-\u001f\u007f]/.test(raw)) {
    return '/'
  }
  let parsed: URL
  try {
    parsed = new URL(raw, PROBE_ORIGIN)
  } catch {
    return '/'
  }
  if (parsed.origin !== PROBE_ORIGIN) {
    return '/'
  }
  let pathname = parsed.pathname
  if (pathname.startsWith('/_/')) {
    pathname = `/${pathname.slice(3)}`
  }
  if (pathname === '' || pathname === '/_') {
    pathname = '/'
  }
  return pathname + parsed.search + parsed.hash
}
