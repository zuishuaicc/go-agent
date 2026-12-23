// HTTP 请求层：统一包络解包、Bearer Token、401 自动刷新单飞。
export interface Envelope<T> {
  code: number
  message: string
  data: T
}

export class ApiError extends Error {
  constructor(
    public code: number,
    message: string,
    public status: number,
  ) {
    super(message)
  }
}

const REFRESH_KEY = 'nx.refresh'
let accessToken: string | null = null
let refreshing: Promise<string | null> | null = null

export function getAccessToken(): string | null {
  return accessToken
}

export function setAccessToken(token: string | null): void {
  accessToken = token
}

async function doRefresh(): Promise<string | null> {
  const refreshToken = localStorage.getItem(REFRESH_KEY)
  if (!refreshToken) return null
  try {
    const res = await fetch('/api/v1/auth/refresh', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      body: JSON.stringify({ refresh_token: refreshToken }),
    })
    const env = (await res.json()) as Envelope<{
      access_token: string
      refresh_token: string
    }>
    if (res.status !== 200 || env.code !== 0 || !env.data) return null
    localStorage.setItem(REFRESH_KEY, env.data.refresh_token)
    accessToken = env.data.access_token
    return accessToken
  } catch {
    return null
  }
}

// 并发 401 共享同一个刷新 Promise，避免 refresh token 被互相挤掉。
export function refreshOnce(): Promise<string | null> {
  refreshing ??= doRefresh().finally(() => {
    refreshing = null
  })
  return refreshing
}

export async function request<T>(
  path: string,
  options: RequestInit = {},
  retry401 = true,
): Promise<T> {
  const headers = new Headers(options.headers)
  if (!(options.body instanceof FormData)) {
    headers.set('Content-Type', 'application/json')
  }
  if (accessToken) {
    headers.set('Authorization', `Bearer ${accessToken}`)
  }

  const res = await fetch(path, { ...options, headers })
  const env = (await res.json().catch(() => ({
    code: -1,
    message: 'invalid response',
    data: null,
  }))) as Envelope<T>

  if (res.status === 401 && retry401) {
    const token = await refreshOnce()
    if (token) return request<T>(path, options, false)
    accessToken = null
    throw new ApiError(20101, '登录已过期', 401)
  }

  if (!res.ok || env.code !== 0) {
    throw new ApiError(env.code ?? -1, env.message || res.statusText, res.status)
  }
  return env.data
}

export interface User {
  user_id?: number
  username: string
  role: string
}

export async function login(username: string, password: string) {
  const data = await request<{
    access_token: string
    refresh_token?: string
    expires_in?: number
  }>(
    '/api/v1/auth/login',
    { method: 'POST', body: JSON.stringify({ username, password }) },
    false,
  )
  accessToken = data.access_token
  if (data.refresh_token) localStorage.setItem(REFRESH_KEY, data.refresh_token)
  // 后端登录接口只返回 TokenPair，用户资料需要再查一次 /me。
  const user = await request<User>('/api/v1/me')
  return { ...data, user }
}

export async function bootstrapUser(): Promise<User | null> {
  if (!localStorage.getItem(REFRESH_KEY)) return null
  const token = await refreshOnce()
  if (!token) return null
  return request<User>('/api/v1/me')
}
