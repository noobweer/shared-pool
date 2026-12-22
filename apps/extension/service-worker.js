// Manifest V3 Service Worker — reads config from chrome.storage.local on every event.
import {
  fetchWithTimeout,
  getConfig,
  isAllowedServerUrl,
  isHttpUrl,
  originPattern,
} from './shared.js'

const MENU_SAVE_PAGE = 'sp-save-page'
const MENU_SAVE_LINK = 'sp-save-link'
const MENU_SAVE_IMAGE = 'sp-save-image'
const ALARM_CLEAR_BADGE = 'sp-clear-badge'

let badgeTimer = null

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

async function clearBadge() {
  if (badgeTimer) {
    clearTimeout(badgeTimer)
    badgeTimer = null
  }
  try {
    await chrome.action.setBadgeText({ text: '' })
  } catch {
    // ignore if action unavailable
  }
}

chrome.alarms.onAlarm.addListener(async (alarm) => {
  if (alarm.name === ALARM_CLEAR_BADGE) {
    await clearBadge()
  }
})

async function flashBadge(text, color) {
  try {
    await chrome.action.setBadgeText({ text })
    await chrome.action.setBadgeBackgroundColor({ color })
    if (badgeTimer) clearTimeout(badgeTimer)
    badgeTimer = setTimeout(() => {
      badgeTimer = null
      chrome.action.setBadgeText({ text: '' }).catch(() => {})
      chrome.alarms.clear(ALARM_CLEAR_BADGE).catch(() => {})
    }, 2500)
    // 1-minute backup alarm in case the MV3 service worker suspends before setTimeout fires.
    chrome.alarms.create(ALARM_CLEAR_BADGE, { delayInMinutes: 1 }).catch(() => {})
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
  if (!isAllowedServerUrl(cfg.serverUrl)) {
    await flashBadge('!', '#dc2626')
    await notify(
      'Insecure server URL',
      'Use https:// for remote servers (http:// is only allowed for localhost).',
    )
    return { ok: false, error: 'Insecure server URL' }
  }
  if (chrome.permissions?.contains) {
    const hasPerm = await chrome.permissions.contains({ origins: [originPattern(cfg.serverUrl)] })
    if (!hasPerm) {
      await flashBadge('!', '#dc2626')
      await notify(
        'Host permission revoked',
        'Open the extension popup and click Connect to restore server access.',
      )
      return { ok: false, error: 'Host permission revoked' }
    }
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
    const detail = err?.detail || `Server returned ${res.status}`
    await flashBadge('!', '#dc2626')
    await notify('Save failed', detail)
    return { ok: false, error: detail }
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
