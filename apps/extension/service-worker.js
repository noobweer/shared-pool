// Manifest V3 Service Worker — zero in-memory state; reads config from chrome.storage.local on every event.

const MENU_SAVE_PAGE = 'sp-save-page'
const MENU_SAVE_LINK = 'sp-save-link'
const MENU_SAVE_IMAGE = 'sp-save-image'
const ALARM_CLEAR_BADGE = 'sp-clear-badge'

function isHttpUrl(url) {
  return typeof url === 'string' && /^https?:\/\//i.test(url.trim())
}

chrome.runtime.onInstalled.addListener(() => {
  chrome.contextMenus.removeAll(() => {
    chrome.contextMenus.create({
      id: MENU_SAVE_PAGE,
      title: 'Save page to Shared Pool',
      contexts: ['page'],
    })
    chrome.contextMenus.create({
      id: MENU_SAVE_LINK,
      title: 'Save link to Shared Pool',
      contexts: ['link'],
    })
    chrome.contextMenus.create({
      id: MENU_SAVE_IMAGE,
      title: 'Save image to Shared Pool',
      contexts: ['image'],
    })
  })
})

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name === ALARM_CLEAR_BADGE) {
    try {
      await chrome.action.setBadgeText({ text: '' })
    } catch {
      // ignore if action unavailable
    }
  }
})

async function getConfig() {
  const data = await chrome.storage.local.get(['serverUrl', 'apiToken', 'defaultSpaceId'])
  return {
    serverUrl: (data.serverUrl || '').replace(/\/+$/, ''),
    apiToken: data.apiToken || '',
    defaultSpaceId: data.defaultSpaceId || '',
  }
}

async function flashBadge(text, color) {
  try {
    await chrome.action.setBadgeText({ text })
    await chrome.action.setBadgeBackgroundColor({ color })
    chrome.alarms.create(ALARM_CLEAR_BADGE, { when: Date.now() + 2500 })
  } catch {
    // ignore badge errors
  }
}

async function notify(title, message) {
  try {
    await chrome.notifications.create({
      type: 'basic',
      iconUrl: chrome.runtime.getURL('icons/icon-128.png'),
      title,
      message,
    })
  } catch {
    // ignore when OS notifications are disabled
  }
}

async function fetchWithTimeout(url, options = {}, timeoutMs = 15000) {
  const controller = new AbortController()
  const timer = setTimeout(() => controller.abort(), timeoutMs)
  try {
    return await fetch(url, { ...options, signal: controller.signal })
  } finally {
    clearTimeout(timer)
  }
}

async function saveURL(targetUrl, spaceId, note = '', tags = []) {
  if (!isHttpUrl(targetUrl)) {
    await flashBadge('!', '#dc2626')
    await notify('Unsupported URL', 'Only http:// and https:// pages can be saved to Shared Pool.')
    return { ok: false, error: 'Unsupported URL scheme' }
  }

  const cfg = await getConfig()
  if (!cfg.serverUrl || !cfg.apiToken) {
    await flashBadge('!', '#dc2626')
    await notify(
      'Shared Pool not configured',
      'Click the extension icon to set your Server URL and API Token.',
    )
    return { ok: false, error: 'Not configured' }
  }

  const body = { url: targetUrl }
  if (spaceId) body.space_id = spaceId
  if (note) body.user_note = note
  if (tags.length) body.tags = tags

  const res = await fetchWithTimeout(`${cfg.serverUrl}/api/v1/items`, {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${cfg.apiToken}`,
    },
    body: JSON.stringify(body),
  })

  if (!res.ok) {
    const err = await res.json().catch(() => ({ detail: `HTTP ${res.status}` }))
    await flashBadge('!', '#dc2626')
    await notify('Save failed', err.detail || `Server returned ${res.status}`)
    return { ok: false, error: err.detail || 'Request failed' }
  }

  const data = await res.json().catch(() => null)
  if (!data?.item) {
    await flashBadge('!', '#dc2626')
    await notify('Save failed', 'Unexpected server response.')
    return { ok: false, error: 'Invalid response' }
  }

  await flashBadge('✓', '#18181b')
  if (data.duplicate) {
    await notify(
      'Already in Shared Pool',
      `Saved in ${data.item.space_name || 'your pool'} (${data.item.ref_tag})`,
    )
  } else {
    await notify('Saved to Shared Pool', `${data.item.title || targetUrl} · ${data.item.ref_tag}`)
  }
  return { ok: true, data }
}

chrome.contextMenus.onClicked.addListener(async (info, tab) => {
  const cfg = await getConfig()
  const spaceId = cfg.defaultSpaceId || ''

  try {
    if (info.menuItemId === MENU_SAVE_IMAGE && info.srcUrl) {
      await saveURL(info.srcUrl, spaceId)
    } else if (info.menuItemId === MENU_SAVE_LINK && info.linkUrl) {
      await saveURL(info.linkUrl, spaceId)
    } else if (info.menuItemId === MENU_SAVE_PAGE && (info.pageUrl || tab?.url)) {
      await saveURL(info.pageUrl || tab.url, spaceId)
    }
  } catch (err) {
    await flashBadge('!', '#dc2626')
    const msg = err?.name === 'AbortError' ? 'Request timed out' : String(err?.message || err)
    await notify('Shared Pool error', msg)
  }
})
