import { createPoolClient, type Item } from '@shared-pool/api-client'

export const api = createPoolClient('')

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

  const res = await fetch('/api/v1/items/upload', {
    method: 'POST',
    credentials: 'include',
    body: form,
  })
  if (!res.ok) {
    const err = await res.json().catch(() => ({ detail: 'Upload failed' }))
    throw new Error(err.detail || 'Upload failed')
  }
  const data = (await res.json()) as { item: Item }
  return data.item
}
