import {
  fetchWithTimeout,
  getConfig,
  isAllowedServerUrl,
  isHttpUrl,
  isLocalHostUrl,
  isPlainHttpUrl,
  originPattern,
} from '../shared.js'

const loadingView = document.getElementById('loading-view')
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
const forceSaveBtn = document.getElementById('force-save')
const copyRefBtn = document.getElementById('copy-ref')

let currentTabUrl = ''
let lastRefTag = ''
let copyTimer = null
let isConfigured = false
let isSaving = false

function showView(name) {
  loadingView.hidden = name !== 'loading'
  settingsView.hidden = name !== 'settings'
  captureView.hidden = name !== 'capture'
  toggleSettingsBtn.hidden = !isConfigured || name === 'loading'
  if (isConfigured) {
    const inSettings = name === 'settings'
    iconSettings.hidden = inSettings
    iconClose.hidden = !inSettings
    toggleSettingsBtn.title = inSettings ? 'Back to save' : 'Connection settings'
    toggleSettingsBtn.setAttribute('aria-label', toggleSettingsBtn.title)
  }
}

async function loadSpaces(cfg, { persistFallback = true } = {}) {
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

  let resolvedSpaceId = ''
  if (cfg.defaultSpaceId && spaces.some((s) => s.id === cfg.defaultSpaceId)) {
    resolvedSpaceId = cfg.defaultSpaceId
  } else {
    resolvedSpaceId = spaces.find((s) => s.is_inbox)?.id || spaces[0]?.id || ''
    if (persistFallback) {
      await chrome.storage.local.set({ defaultSpaceId: resolvedSpaceId })
    }
  }
  if (resolvedSpaceId) spaceSelect.value = resolvedSpaceId
  return resolvedSpaceId
}

function setResult(text, { isError = false, refTag = '', showForce = false } = {}) {
  if (copyTimer) {
    clearTimeout(copyTimer)
    copyTimer = null
  }
  resultText.textContent = text
  resultBox.classList.toggle('is-error', isError)
  forceSaveBtn.hidden = !showForce
  if (refTag) {
    lastRefTag = refTag
    copyRefBtn.textContent = refTag
    copyRefBtn.hidden = false
  } else {
    lastRefTag = ''
    copyRefBtn.hidden = true
  }
  resultBox.hidden = false
}

function updateTabValidityUI() {
  if (!isHttpUrl(currentTabUrl)) {
    saveBtn.disabled = true
    setResult('Only http:// and https:// pages can be saved.', { isError: true })
  } else {
    saveBtn.disabled = false
  }
}

async function init() {
  showView('loading')
  const cfg = await getConfig()
  serverUrlInput.value = cfg.serverUrl || 'http://localhost:8080'
  apiTokenInput.value = cfg.apiToken || ''

  try {
    const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
    currentTabUrl = tab?.url || ''
    tabTitleEl.textContent = tab?.title || 'Untitled page'
    tabUrlEl.textContent = currentTabUrl
  } catch {
    currentTabUrl = ''
    tabTitleEl.textContent = 'Untitled page'
    tabUrlEl.textContent = ''
  }
  updateTabValidityUI()

  if (!cfg.serverUrl || !cfg.apiToken) {
    isConfigured = false
    showView('settings')
    return
  }
  if (!isAllowedServerUrl(cfg.serverUrl)) {
    isConfigured = false
    settingsMsg.textContent = 'Use https:// for remote servers (http:// is only for localhost).'
    settingsMsg.classList.add('is-error')
    showView('settings')
    return
  }

  try {
    const hasPerm = await chrome.permissions.contains({
      origins: [originPattern(cfg.serverUrl)],
    })
    if (!hasPerm) {
      isConfigured = false
      settingsMsg.textContent = 'Host permission was revoked. Click Connect to restore access.'
      settingsMsg.classList.add('is-error')
      showView('settings')
      return
    }
    await loadSpaces(cfg)
    isConfigured = true
    showView('capture')
  } catch {
    isConfigured = false
    settingsMsg.textContent = 'Could not connect. Check Server URL & API Token.'
    settingsMsg.classList.add('is-error')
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
  settingsMsg.classList.remove('is-error')
  if (!isHttpUrl(serverUrl) || !apiToken) {
    settingsMsg.textContent = 'Enter a valid http(s) Server URL and API Token.'
    settingsMsg.classList.add('is-error')
    return
  }
  if (isPlainHttpUrl(serverUrl) && !isLocalHostUrl(serverUrl)) {
    settingsMsg.textContent = 'Use https:// for remote servers (http:// is only for localhost).'
    settingsMsg.classList.add('is-error')
    return
  }
  if (!isAllowedServerUrl(serverUrl)) {
    settingsMsg.textContent = 'Server URL must not include embedded username or password.'
    settingsMsg.classList.add('is-error')
    return
  }

  saveSettingsBtn.disabled = true
  saveSettingsBtn.textContent = 'Connecting…'
  settingsMsg.textContent = 'Testing connection…'
  try {
    // Request host permission first (keeps user gesture intact in Chrome/Firefox MV3).
    const granted = await chrome.permissions.request({
      origins: [originPattern(serverUrl)],
    })
    if (!granted) {
      settingsMsg.textContent =
        'Host permission denied. Allow access to your server URL to connect.'
      settingsMsg.classList.add('is-error')
      return
    }

    const prevCfg = await getConfig()
    const preserveDefault =
      prevCfg.serverUrl.toLowerCase() === serverUrl.toLowerCase() ? prevCfg.defaultSpaceId : ''
    // Verify connection BEFORE persisting credentials or defaultSpaceId.
    const resolvedSpaceId = await loadSpaces(
      { serverUrl, apiToken, defaultSpaceId: preserveDefault },
      { persistFallback: false },
    )
    await chrome.storage.local.set({
      serverUrl,
      apiToken,
      defaultSpaceId: resolvedSpaceId,
    })
    isConfigured = true
    settingsMsg.textContent = ''
    showView('capture')
  } catch (err) {
    const msg = err?.name === 'AbortError' ? 'Connection timed out' : err?.message || String(err)
    settingsMsg.textContent = `Connection failed: ${msg}`
    settingsMsg.classList.add('is-error')
  } finally {
    saveSettingsBtn.disabled = false
    saveSettingsBtn.textContent = 'Connect'
  }
})

spaceSelect.addEventListener('change', async () => {
  try {
    await chrome.storage.local.set({ defaultSpaceId: spaceSelect.value })
  } catch (err) {
    setResult(`Could not save default space: ${err?.message || err}`, { isError: true })
  }
})

async function submitCapture(force = false) {
  if (isSaving || !isHttpUrl(currentTabUrl)) return
  isSaving = true
  saveBtn.disabled = true
  forceSaveBtn.disabled = true
  saveBtn.textContent = 'Saving…'
  resultBox.hidden = true

  try {
    const cfg = await getConfig()
    if (!cfg.serverUrl || !cfg.apiToken) {
      isConfigured = false
      settingsMsg.textContent = 'Enter your Server URL and API Token to save pages.'
      settingsMsg.classList.add('is-error')
      showView('settings')
      return
    }
    if (!isAllowedServerUrl(cfg.serverUrl)) {
      isConfigured = false
      settingsMsg.textContent = 'Use https:// for remote servers (http:// is only for localhost).'
      settingsMsg.classList.add('is-error')
      showView('settings')
      return
    }

    const tags = tagsInput.value
      .split(',')
      .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
      .filter(Boolean)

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
        force,
      }),
    })
    const data = await res.json().catch(() => null)
    if (!res.ok) {
      setResult(data?.detail || `Save failed (HTTP ${res.status})`, { isError: true })
      return
    }
    if (!data?.item) {
      setResult('Unexpected server response', { isError: true })
      return
    }

    if (data.duplicate) {
      setResult(`Already in ${data.item.space_name || 'pool'}`, {
        refTag: data.item.ref_tag,
        showForce: true,
      })
    } else {
      setResult(`Saved to ${data.item.space_name || 'pool'}`, {
        refTag: data.item.ref_tag,
      })
    }
  } catch (err) {
    const msg = err?.name === 'AbortError' ? 'Request timed out' : err?.message || String(err)
    setResult(`Error: ${msg}`, { isError: true })
  } finally {
    isSaving = false
    saveBtn.disabled = !isHttpUrl(currentTabUrl)
    forceSaveBtn.disabled = false
    saveBtn.textContent = 'Save tab'
  }
}

captureForm.addEventListener('submit', async (e) => {
  e.preventDefault()
  await submitCapture(false)
})

forceSaveBtn.addEventListener('click', async () => {
  await submitCapture(true)
})

copyRefBtn.addEventListener('click', async () => {
  if (!lastRefTag) return
  const tag = lastRefTag
  try {
    await navigator.clipboard.writeText(tag)
    if (lastRefTag !== tag) return
    copyRefBtn.textContent = 'Copied ✓'
    if (copyTimer) clearTimeout(copyTimer)
    copyTimer = setTimeout(() => {
      copyTimer = null
      if (lastRefTag === tag) {
        copyRefBtn.textContent = tag
      }
    }, 1500)
  } catch {
    if (lastRefTag !== tag) return
    copyRefBtn.textContent = 'Copy failed'
  }
})

init()
