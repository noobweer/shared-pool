import { createPoolClient, type Item } from '@shared-pool/api-client'

export const API_BASE_URL = (import.meta.env.VITE_API_BASE_URL ?? '').replace(/\/+$/, '')

export const api = createPoolClient(API_BASE_URL)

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
  if (/^(https?:|data:|blob:)/i.test(path)) return path
  if (!API_BASE_URL) return path
  return `${API_BASE_URL}${path.startsWith('/') ? path : `/${path}`}`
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

  const res = await fetch(`${API_BASE_URL}/api/v1/items/upload`, {
    method: 'POST',
    credentials: 'include',
    body: form,
  })
  if (res.status === 401 && unauthorizedHandler) {
    unauthorizedHandler()
  }
  if (!res.ok) {
    const err = await res.json().catch(() => ({ detail: 'Upload failed' }))
    throw new Error(err.detail || 'Upload failed')
  }
  const data = (await res.json()) as { item: Item }
  return data.item
}
