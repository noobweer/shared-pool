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
    return u.hostname === 'localhost' || u.hostname === '127.0.0.1' || u.hostname === '[::1]'
  } catch {
    return false
  }
}

export function originPattern(serverUrl) {
  const u = new URL(serverUrl.trim())
  return `${u.origin}/*`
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
