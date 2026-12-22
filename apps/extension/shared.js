export function isHttpUrl(url) {
  if (typeof url !== 'string') return false
  try {
    const u = new URL(url.trim())
    return u.protocol === 'http:' || u.protocol === 'https:'
  } catch {
    return false
  }
}

export function isPlainHttpUrl(url) {
  if (typeof url !== 'string') return false
  try {
    return new URL(url.trim()).protocol === 'http:'
  } catch {
    return false
  }
}

export function isLocalHostUrl(url) {
  try {
    const u = new URL(url.trim())
    const h = u.hostname.toLowerCase().replace(/\.+$/, '')
    return (
      h === 'localhost' ||
      h === '[::1]' ||
      h === '[::ffff:127.0.0.1]' ||
      h === '[::ffff:7f00:1]' ||
      /^127\.\d{1,3}\.\d{1,3}\.\d{1,3}$/.test(h)
    )
  } catch {
    return false
  }
}

export function isAllowedServerUrl(url) {
  if (!isHttpUrl(url)) return false
  try {
    const u = new URL(url.trim())
    if (u.username || u.password) return false
    if (u.protocol === 'http:' && !isLocalHostUrl(url)) return false
    return true
  } catch {
    return false
  }
}

export function originPattern(serverUrl) {
  if (!isHttpUrl(serverUrl)) {
    throw new Error('Server URL must be http:// or https://')
  }
  const u = new URL(serverUrl.trim())
  // Firefox rejects ports in match patterns (Bugzilla #1362809); omitting port matches all ports on host in both Chrome & Firefox.
  return `${u.protocol}//${u.hostname}/*`
}

export async function fetchWithTimeout(url, options = {}, timeoutMs = 15000) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  try {
    return await fetch(url, { ...options, signal: controller.signal })
  } finally {
    clearTimeout(timer)
  }
}

export async function getConfig() {
  const data = await chrome.storage.local.get(['serverUrl', 'apiToken', 'defaultSpaceId'])
  return {
    serverUrl: (data.serverUrl || '').replace(/\/+$/, ''),
    apiToken: data.apiToken || '',
    defaultSpaceId: data.defaultSpaceId || '',
  }
}

export async function saveItemURL(cfg, { url, spaceId = '', note = '', tags = [], force = false }) {
  const body = { url }
  if (spaceId) body.space_id = spaceId
  if (note) body.user_note = note
  if (tags.length) body.tags = tags
  if (force) body.force = true

  const res = await fetchWithTimeout(`${cfg.serverUrl}/api/v1/items`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${cfg.apiToken}`,
    },
    body: JSON.stringify(body),
  })
  const data = await res.json().catch(() => null)
  if (!res.ok) {
    return {
      ok: false,
      status: res.status,
      error: data?.detail || `Server returned ${res.status}`,
    }
  }
  if (!data?.item) {
    return { ok: false, status: res.status, error: 'Unexpected server response.' }
  }
  return { ok: true, status: res.status, data }
}
