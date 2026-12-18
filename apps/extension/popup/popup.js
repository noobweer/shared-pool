const settingsView = document.getElementById('settings-view')
const captureView = document.getElementById('capture-view')
const toggleSettingsBtn = document.getElementById('toggle-settings')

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

async function getConfig() {
  const data = await chrome.storage.sync.get(['serverUrl', 'apiToken', 'defaultSpaceId'])
  return {
    serverUrl: (data.serverUrl || '').replace(/\/+$/, ''),
    apiToken: data.apiToken || '',
    defaultSpaceId: data.defaultSpaceId || '',
  }
}

function showView(name) {
  settingsView.hidden = name !== 'settings'
  captureView.hidden = name !== 'capture'
}

async function loadSpaces(cfg) {
  const res = await fetch(`${cfg.serverUrl}/api/v1/spaces`, {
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

async function init() {
  const cfg = await getConfig()
  serverUrlInput.value = cfg.serverUrl || 'http://localhost:8080'
  apiTokenInput.value = cfg.apiToken || ''

  const [tab] = await chrome.tabs.query({ active: true, currentWindow: true })
  currentTabUrl = tab?.url || ''
  currentTabTitle = tab?.title || ''
  tabTitleEl.textContent = currentTabTitle || 'Untitled page'
  tabUrlEl.textContent = currentTabUrl

  if (!cfg.serverUrl || !cfg.apiToken) {
    showView('settings')
    return
  }

  try {
    await loadSpaces(cfg)
    showView('capture')
  } catch {
    settingsMsg.textContent = 'Could not connect. Check Server URL & API Token.'
    showView('settings')
  }
}

toggleSettingsBtn.addEventListener('click', () => {
  showView(settingsView.hidden ? 'settings' : 'capture')
})

saveSettingsBtn.addEventListener('click', async () => {
  const serverUrl = serverUrlInput.value.trim().replace(/\/+$/, '')
  const apiToken = apiTokenInput.value.trim()
  if (!serverUrl || !apiToken) {
    settingsMsg.textContent = 'Enter both Server URL and API Token.'
    return
  }
  settingsMsg.textContent = 'Testing connection…'
  try {
    await chrome.storage.sync.set({ serverUrl, apiToken })
    await loadSpaces({ serverUrl, apiToken, defaultSpaceId: '' })
    settingsMsg.textContent = 'Connected!'
    showView('capture')
  } catch (err) {
    settingsMsg.textContent = `Connection failed: ${err.message}`
  }
})

spaceSelect.addEventListener('change', async () => {
  await chrome.storage.sync.set({ defaultSpaceId: spaceSelect.value })
})

saveBtn.addEventListener('click', async () => {
  if (!currentTabUrl) return
  const cfg = await getConfig()
  saveBtn.disabled = true
  saveBtn.textContent = 'Saving…'
  resultBox.hidden = true

  const tags = tagsInput.value
    .split(',')
    .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
    .filter(Boolean)

  try {
    const res = await fetch(`${cfg.serverUrl}/api/v1/items`, {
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
    const data = await res.json()
    if (!res.ok) {
      resultText.textContent = data.detail || 'Save failed'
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
    resultText.textContent = `Error: ${err.message}`
    copyRefBtn.hidden = true
    resultBox.hidden = false
  } finally {
    saveBtn.disabled = false
    saveBtn.textContent = 'Save tab'
  }
})

copyRefBtn.addEventListener('click', async () => {
  if (!lastRefTag) return
  await navigator.clipboard.writeText(lastRefTag)
  copyRefBtn.textContent = 'Copied ✓'
  setTimeout(() => {
    copyRefBtn.textContent = lastRefTag
  }, 1500)
})

init()
