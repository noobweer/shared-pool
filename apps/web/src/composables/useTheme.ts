import { usePreferredDark } from '@vueuse/core'
import { computed, ref, watchEffect } from 'vue'

export type ThemePreference = 'system' | 'light' | 'dark'

const STORAGE_KEY = 'sp-color-scheme'

function readStored(): ThemePreference {
  try {
    const v = localStorage.getItem(STORAGE_KEY)
    if (v === 'light' || v === 'dark') return v
  } catch {
    // ignore storage errors
  }
  return 'system'
}

const preference = ref<ThemePreference>(readStored())
let storageListenerBound = false

function syncMeta(pref: ThemePreference, resolved: 'light' | 'dark') {
  const colorSchemeMeta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
  if (colorSchemeMeta) {
    colorSchemeMeta.content = pref === 'system' ? 'light dark' : pref
  }
  const themeColor = resolved === 'dark' ? '#0e0e10' : '#f8f8f9'
  document.querySelectorAll<HTMLMetaElement>('meta[name="theme-color"]').forEach((m) => {
    if (pref !== 'system') {
      m.content = themeColor
    } else if (m.media.includes('dark')) {
      m.content = '#0e0e10'
    } else {
      m.content = '#f8f8f9'
    }
  })
}

export function useTheme() {
  const prefersDark = usePreferredDark()

  const resolvedTheme = computed<'light' | 'dark'>(() => {
    if (preference.value === 'system') {
      return prefersDark.value ? 'dark' : 'light'
    }
    return preference.value
  })

  if (typeof window !== 'undefined' && !storageListenerBound) {
    storageListenerBound = true
    window.addEventListener('storage', (e: StorageEvent) => {
      if (e.key === STORAGE_KEY) {
        preference.value = readStored()
      }
    })
  }

  watchEffect(() => {
    if (typeof document !== 'undefined') {
      syncMeta(preference.value, resolvedTheme.value)
    }
  })

  function setTheme(next: ThemePreference) {
    preference.value = next
    try {
      if (next === 'system') {
        localStorage.removeItem(STORAGE_KEY)
      } else {
        localStorage.setItem(STORAGE_KEY, next)
      }
    } catch {
      // ignore storage errors
    }
  }

  // Modern Web Guidance 2-state chrome toggle: flips rendered scheme; reverts to system when matching OS
  function toggleTheme() {
    const target = resolvedTheme.value === 'dark' ? 'light' : 'dark'
    const osScheme = prefersDark.value ? 'dark' : 'light'
    setTheme(target === osScheme ? 'system' : target)
  }

  return {
    preference,
    resolvedTheme,
    setTheme,
    toggleTheme,
  }
}
