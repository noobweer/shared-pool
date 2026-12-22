import { createPoolClient, type Item } from '@shared-pool/api-client'

export const API_BASE_URL = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '')

export const api = createPoolClient(API_BASE_URL)

export class ApiError extends Error {
  readonly status: number

  constructor(status: number, message: string) {
    super(message)
    this.name = 'ApiError'
    this.status = status
  }
}

export function toApiError(
  error: unknown,
  response?: Response,
  fallback = 'Request failed',
): ApiError {
  const errObj = error as { detail?: string; title?: string; status?: number } | null
  const status = response?.status ?? errObj?.status ?? 500
  const message = errObj?.detail || errObj?.title || fallback
  return new ApiError(status, message)
}

let unauthorizedHandler: (() => void) | null = null

export function setUnauthorizedHandler(fn: (() => void) | null) {
  unauthorizedHandler = fn
}

api.use({
  onResponse({ request, response }) {
    if (response.status === 401 && unauthorizedHandler) {
      const path = new URL(request.url, window.location.origin).pathname
      if (!path.startsWith('/api/v1/auth/')) {
        unauthorizedHandler()
      }
    }
    return response
  },
})

export function resolveMediaUrl(path?: string | null): string {
  if (!path) return ''
  const trimmed = path.trim()
  if (!trimmed) return ''
  if (/^(https?:|blob:)/i.test(trimmed)) return trimmed
  // Block scheme-relative (//evil.com) and non-HTTP schemes (data:, javascript:, etc.).
  if (trimmed.startsWith('//') || /^[a-z][a-z0-9+.-]*:/i.test(trimmed)) return ''
  if (!API_BASE_URL) return trimmed.startsWith('/') ? trimmed : `/${trimmed}`
  return `${API_BASE_URL}${trimmed.startsWith('/') ? trimmed : `/${trimmed}`}`
}

export function safeHttpUrl(raw?: string | null): string {
  if (!raw) return ''
  try {
    const parsed = new URL(raw, window.location.origin)
    if (parsed.protocol === 'http:' || parsed.protocol === 'https:') {
      return parsed.toString()
    }
  } catch {
    // ignore malformed URLs
  }
  return ''
}

export async function uploadImageItem(payload: {
  file: File
  spaceId?: string
  title?: string
  userNote?: string
  tags?: string[]
}): Promise<Item> {
  const form = new FormData()
  form.append('file', payload.file)
  if (payload.spaceId) form.append('space_id', payload.spaceId)
  if (payload.title) form.append('title', payload.title)
  if (payload.userNote) form.append('user_note', payload.userNote)
  if (payload.tags?.length) form.append('tags', payload.tags.join(','))

  const { data, error, response } = await api.POST('/api/v1/items/upload', {
    body: {
      file: payload.file as unknown as string,
      space_id: payload.spaceId,
      title: payload.title,
      user_note: payload.userNote,
      tags: payload.tags?.length ? payload.tags.join(',') : undefined,
    },
    bodySerializer: () => form,
  })
  if (error || !data?.item) {
    throw toApiError(error, response, 'Upload failed')
  }
  return data.item
}
