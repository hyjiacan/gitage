import axios, { type AxiosRequestConfig } from 'axios'

export class ApiClientError extends Error {
  code: string
  status: number
  details?: Record<string, unknown>

  constructor(code: string, message: string, status = 0, details?: Record<string, unknown>) {
    super(message)
    this.name = 'ApiClientError'
    this.code = code
    this.status = status
    this.details = details
  }
}

const http = axios.create({
  baseURL: '/api/v1',
  timeout: 30000,
  headers: { 'X-Requested-With': 'XMLHttpRequest' },
})

http.interceptors.response.use(
  (resp) => resp,
  (error) => {
    const resp = error.response
    const env = resp?.data?.error
    const status: number = resp?.status ?? 0
    const code: string = env?.code ?? (status === 0 ? 'NETWORK' : 'INTERNAL')
    const message: string = env?.message ?? (status === 0 ? '网络连接失败，请检查服务是否可用' : error.message || '请求失败')
    if (status === 401 && typeof window !== 'undefined') {
      window.dispatchEvent(new CustomEvent('gitage:unauthorized'))
    }
    return Promise.reject(new ApiClientError(code, message, status, env?.details))
  },
)

export async function apiGet<T>(url: string, params?: Record<string, unknown>, config?: AxiosRequestConfig): Promise<T> {
  const resp = await http.get<T>(url, { params, ...config })
  return resp.data
}

export async function apiPost<T>(url: string, body?: unknown, config?: AxiosRequestConfig): Promise<T> {
  const resp = await http.post<T>(url, body, config)
  return resp.data
}

export async function apiPut<T>(url: string, body?: unknown): Promise<T> {
  const resp = await http.put<T>(url, body)
  return resp.data
}

export async function apiPatch<T>(url: string, body?: unknown): Promise<T> {
  const resp = await http.patch<T>(url, body)
  return resp.data
}

export async function apiDelete<T = void>(url: string, params?: Record<string, unknown>): Promise<T> {
  const resp = await http.delete<T>(url, { params })
  return resp.data
}

export function errorMessage(err: unknown): string {
  if (err instanceof ApiClientError) return err.message
  if (err instanceof Error) return err.message
  return '未知错误'
}

export default http
