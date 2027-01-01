export interface FieldError {
  code?: string
  message?: string
}

interface ApiErrorBody {
  status?: number
  message?: string
  data?: Record<string, unknown>
}

export class ApiError extends Error {
  readonly status: number
  readonly data: Record<string, unknown>

  constructor(status: number, message: string, data: Record<string, unknown> = {}) {
    super(message)
    this.name = 'ApiError'
    this.status = status
    this.data = data
  }
}

export function fieldErrors(error: unknown): Record<string, string> {
  if (!(error instanceof ApiError)) {
    return {}
  }
  const fields: Record<string, string> = {}
  for (const [name, raw] of Object.entries(error.data)) {
    if (raw && typeof raw === 'object') {
      const message = (raw as FieldError).message
      if (typeof message === 'string' && message !== '') {
        fields[name] = message
      }
    }
  }
  return fields
}

interface ApiOptions {
  method?: string
  body?: unknown
  query?: Record<string, string | number | boolean | undefined>
  headers?: Record<string, string>
  signal?: AbortSignal
  skipAuth?: boolean
  skipUnauthorizedHandler?: boolean
}

let tokenGetter: () => string | null = () => null
let unauthorizedHandler: (() => void) | null = null

export function configureApi(options: {
  getToken: () => string | null
  onUnauthorized?: (() => void) | null
}): void {
  tokenGetter = options.getToken
  unauthorizedHandler = options.onUnauthorized ?? null
}

export async function apiRequest<T>(path: string, options: ApiOptions = {}): Promise<T> {
  const params = new URLSearchParams()
  for (const [key, value] of Object.entries(options.query ?? {})) {
    if (value !== undefined) {
      params.set(key, String(value))
    }
  }
  const query = params.toString()
  const url = `/api${path}${query ? `?${query}` : ''}`

  const isFormData =
    typeof FormData !== 'undefined' && options.body instanceof FormData
  const headers: Record<string, string> = { Accept: 'application/json', ...options.headers }
  if (options.body !== undefined && !isFormData) {
    headers['Content-Type'] = 'application/json'
  }
  if (!options.skipAuth) {
    const token = tokenGetter()
    if (token) {
      headers.Authorization = token
    }
  }

  let response: Response
  try {
    const body =
      options.body === undefined
        ? undefined
        : isFormData
          ? (options.body as FormData)
          : JSON.stringify(options.body)
    response = await fetch(url, {
      method: options.method ?? 'GET',
      headers,
      body,
      signal: options.signal,
    })
  } catch (error) {
    if (error instanceof DOMException && error.name === 'AbortError') {
      throw new ApiError(0, 'The request timed out or was cancelled.')
    }
    throw new ApiError(0, 'Unable to reach the server. Check your connection and try again.')
  }

  const text = await response.text()
  let payload: unknown = null
  if (text !== '') {
    try {
      payload = JSON.parse(text)
    } catch {
      payload = null
    }
  }

  if (!response.ok) {
    const body = (payload ?? {}) as ApiErrorBody
    const message =
      typeof body.message === 'string' && body.message !== ''
        ? body.message
        : `Request failed with status ${response.status}.`
    let data: Record<string, unknown>
    if (body.data && typeof body.data === 'object') {
      data = body.data as Record<string, unknown>
    } else {
      const entries = Object.entries(body)
      const fields = entries.filter(([key]) => key !== 'status' && key !== 'message')
      data = Object.fromEntries(fields)
    }
    if (
      (response.status === 401 || response.status === 403) &&
      !options.skipUnauthorizedHandler
    ) {
      unauthorizedHandler?.()
    }
    throw new ApiError(response.status, message, data)
  }

  return payload as T
}
