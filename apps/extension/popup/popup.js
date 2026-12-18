const settingsView = document.getElementById('settings-view')
const captureView = document.getElementById('capture-view')
const settingsForm = document.getElementById('settings-form')
const captureForm = document.getElementById('capture-form')
const toggleSettingsBtn = document.getElementById('toggle-settings')
const iconSettings = document.getElementById('icon-settings')
const iconClose = document.getElementById('icon-close')

const serverUrlInput = document.getElementById('server-url')
const apiTokenInput = document.getElementById('api-token')
const saveSettingsBtn = document.getElementById('save-settings')
const settingsMsg = document.getElementById('settings-msg')

const tabTitleEl = document.getElementById('tab-title')
const tabUrlEl = document.getElementById('tab-url')
const spaceSelect = document.getElementById('space-select')
const tagsInput = document.getElementById('tags-input')
const noteInput = document.getElementById('note-input')
const saveBtn = document.getElementById('save-btn')
const resultBox = document.getElementById('result-box')
const resultText = document.getElementById('result-text')
const copyRefBtn = document.getElementById('copy-ref')

let currentTabUrl = ''
let currentTabTitle = ''
let lastRefTag = ''
let isConfigured = false

function isHttpUrl(url) {
  return typeof url === 'string' && /^https?:\/\//i.test(url.trim())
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

async function getConfig() {
  const data = await chrome.storage.local.get(['serverUrl', 'apiToken', 'defaultSpaceId'])
  return {
    serverUrl: (data.serverUrl || '').replace(/\/+$/, ''),
    apiToken: data.apiToken || '',
    defaultSpaceId: data.defaultSpaceId || '',
  }
}

function showView(name) {
  settingsView.hidden = name !== 'settings'
  captureView.hidden = name !== 'capture'
  toggleSettingsBtn.hidden = !isConfigured
  if (isConfigured) {
    const inSettings = name === 'settings'
    iconSettings.hidden = inSettings
    iconClose.hidden = !inSettings
    toggleSettingsBtn.title = inSettings ? 'Back to save' : 'Connection settings'
    toggleSettingsBtn.setAttribute('aria-label', toggleSettingsBtn.title)
  }
}

async function loadSpaces(cfg) {
  const res = await fetchWithTimeout(`${cfg.serverUrl}/api/v1/spaces`, {
    headers: { Authorization: `Bearer ${cfg.apiToken}` },
  })
  if (!res.ok) throw new Error(`Server returned ${res.status}`)
  const data = await res.json()
  const spaces = data.spaces || []

  spaceSelect.innerHTML = ''
  for (const sp of spaces) {
    const opt = document.createElement('option')
    opt.value = sp.id
    opt.textContent = sp.name
    spaceSelect.appendChild(opt)
  }

  if (cfg.defaultSpaceId && spaces.some((s) => s.id === cfg.defaultSpaceId)) {
    spaceSelect.value = cfg.defaultSpaceId
  }
}

function updateTabValidityUI() {
  if (!isHttpUrl(currentTabUrl)) {
    saveBtn.disabled = true
    resultText.textContent = 'Only http:// and https:// pages can be saved.'
    copyRefBtn.hidden = true
    resultBox.hidden = false
  } else {
    saveBtn.disabled = false
  }
}

async function init() {
  const cfg = await getConfig()
  serverUrlInput.value = cfg.serverUrl || 'http://localhost:8080'
  apiTokenInput.value = cfg.apiToken || ''

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
  currentTabUrl = tab?.url || ''
  currentTabTitle = tab?.title || ''
  tabTitleEl.textContent = currentTabTitle || 'Untitled page'
  tabUrlEl.textContent = currentTabUrl
  updateTabValidityUI()

  if (!cfg.serverUrl || !cfg.apiToken) {
    isConfigured = false
    showView('settings')
    return
  }

  try {
    await loadSpaces(cfg)
    isConfigured = true
    showView('capture')
  } catch {
    isConfigured = false
    settingsMsg.textContent = 'Could not connect. Check Server URL & API Token.'
    showView('settings')
  }
}

toggleSettingsBtn.addEventListener('click', () => {
  if (!isConfigured && !settingsView.hidden) return
  showView(settingsView.hidden ? 'settings' : 'capture')
})

settingsForm.addEventListener('submit', async (e) => {
  e.preventDefault()
  const serverUrl = serverUrlInput.value.trim().replace(/\/+$/, '')
  const apiToken = apiTokenInput.value.trim()
  if (!isHttpUrl(serverUrl) || !apiToken) {
    settingsMsg.textContent = 'Enter a valid http(s) Server URL and API Token.'
    return
  }

  saveSettingsBtn.disabled = true
  saveSettingsBtn.textContent = 'Connecting…'
  settingsMsg.textContent = 'Testing connection…'
  try {
    // Verify connection BEFORE persisting credentials
    await loadSpaces({ serverUrl, apiToken, defaultSpaceId: '' })
    await chrome.storage.local.set({ serverUrl, apiToken })
    isConfigured = true
    settingsMsg.textContent = 'Connected!'
    showView('capture')
  } catch (err) {
    const msg = err?.name === 'AbortError' ? 'Connection timed out' : err?.message || String(err)
    settingsMsg.textContent = `Connection failed: ${msg}`
  } finally {
    saveSettingsBtn.disabled = false
    saveSettingsBtn.textContent = 'Connect'
  }
})

spaceSelect.addEventListener('change', async () => {
  await chrome.storage.local.set({ defaultSpaceId: spaceSelect.value })
})

captureForm.addEventListener('submit', async (e) => {
  e.preventDefault()
  if (!isHttpUrl(currentTabUrl)) return
  const cfg = await getConfig()
  saveBtn.disabled = true
  saveBtn.textContent = 'Saving…'
  resultBox.hidden = true

  const tags = tagsInput.value
    .split(',')
    .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
    .filter(Boolean)

  try {
    const res = await fetchWithTimeout(`${cfg.serverUrl}/api/v1/items`, {
      method: 'POST',
      headers: {
        'Content-Type': 'application/json',
        Authorization: `Bearer ${cfg.apiToken}`,
      },
      body: JSON.stringify({
        url: currentTabUrl,
        space_id: spaceSelect.value || undefined,
        user_note: noteInput.value.trim(),
        tags,
      }),
    })
    const data = await res.json().catch(() => null)
    if (!res.ok) {
      resultText.textContent = data?.detail || `Save failed (HTTP ${res.status})`
      copyRefBtn.hidden = true
      resultBox.hidden = false
      return
    }
    if (!data?.item) {
      resultText.textContent = 'Unexpected server response'
      copyRefBtn.hidden = true
      resultBox.hidden = false
      return
    }

    lastRefTag = data.item.ref_tag
    resultText.textContent = data.duplicate
      ? `Already in ${data.item.space_name || 'pool'}`
      : `Saved to ${data.item.space_name || 'pool'}`
    copyRefBtn.textContent = lastRefTag
    copyRefBtn.hidden = false
    resultBox.hidden = false
  } catch (err) {
    const msg = err?.name === 'AbortError' ? 'Request timed out' : err?.message || String(err)
    resultText.textContent = `Error: ${msg}`
    copyRefBtn.hidden = true
    resultBox.hidden = false
  } finally {
    saveBtn.disabled = !isHttpUrl(currentTabUrl)
    saveBtn.textContent = 'Save tab'
  }
})

copyRefBtn.addEventListener('click', async () => {
  if (!lastRefTag) return
  try {
    await navigator.clipboard.writeText(lastRefTag)
    copyRefBtn.textContent = 'Copied ✓'
    setTimeout(() => {
      copyRefBtn.textContent = lastRefTag
    }, 1500)
  } catch {
    copyRefBtn.textContent = 'Copy failed'
  }
})

init()
