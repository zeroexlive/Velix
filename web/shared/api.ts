// Minimal API client. Session cookies are HttpOnly; the CSRF cookie is
// read here for the double-submit header. No tokens in localStorage.
export interface ApiError {
  code: string
  message: string
  request_id: string
}

export class ApiFailure extends Error {
  code: string
  status: number
  constructor(status: number, err: ApiError) {
    super(err.message)
    this.status = status
    this.code = err.code
  }
}

function csrfToken(staff: boolean, demo = false): string | null {
  const name = staff ? 'velix_staff_csrf' : demo ? 'velix_demo_csrf' : 'velix_csrf'
  for (const part of document.cookie.split(';')) {
    const [k, ...rest] = part.trim().split('=')
    if (k === name) return decodeURIComponent(rest.join('='))
  }
  return null
}

export async function api<T>(path: string, init: RequestInit = {}): Promise<T> {
  const staff = path.startsWith('/staff/')
  const headers = new Headers(init.headers)
  headers.set('Content-Type', 'application/json')
  if (init.method && init.method !== 'GET') {
    const csrf =
      (path.startsWith('/api/v1/demo') ? csrfToken(false, true) : null) ?? csrfToken(staff)
    if (csrf) headers.set('X-CSRF-Token', csrf)
  }
  const res = await fetch(path, { ...init, headers, credentials: 'same-origin' })
  const body = (await res.json().catch(() => ({}))) as T & ApiError
  if (!res.ok) {
    throw new ApiFailure(res.status, {
      code: body.code ?? 'internal',
      message: body.message ?? res.statusText,
      request_id: body.request_id ?? '',
    })
  }
  return body
}

export interface AccountView {
  uid: string
  realm: string
  email: string
  locale: string
  status: string
  roles: string[]
  permissions: string[]
  mfa_enabled: boolean
  mfa_required: boolean
  email_verified: boolean
}

export interface SessionView {
  id: string
  created_at: string
  expires_at: string
  last_seen_at: string
  active: boolean
  current: boolean
  browser?: string
  os?: string
  device_class?: string
  ip_prefix?: string
}
