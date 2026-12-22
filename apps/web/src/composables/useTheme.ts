import { usePreferredDark } from '@vueuse/core'
import { computed, effectScope, ref, watchEffect } from 'vue'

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
const themeScope = effectScope(true)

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

let initialized = false
let prefersDarkRef = ref(false)
let resolvedThemeRef = computed<'light' | 'dark'>(() =>
  preference.value === 'system' ? (prefersDarkRef.value ? 'dark' : 'light') : preference.value,
)

function ensureInitialized() {
  if (initialized) return
  initialized = true
  themeScope.run(() => {
    prefersDarkRef = usePreferredDark()
    resolvedThemeRef = computed<'light' | 'dark'>(() =>
      preference.value === 'system' ? (prefersDarkRef.value ? 'dark' : 'light') : preference.value,
    )
    watchEffect(() => {
      if (typeof document !== 'undefined') {
        syncMeta(preference.value, resolvedThemeRef.value)
      }
    })
  })
  if (typeof window !== 'undefined') {
    window.addEventListener('storage', (e: StorageEvent) => {
      if (e.key === STORAGE_KEY || e.key === null) {
        preference.value = readStored()
      }
    })
  }
}

export function useTheme() {
  ensureInitialized()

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

  // 2-state chrome toggle: flips rendered scheme; reverts to system when matching OS
  function toggleTheme() {
    const target = resolvedThemeRef.value === 'dark' ? 'light' : 'dark'
    const osScheme = prefersDarkRef.value ? 'dark' : 'light'
    setTheme(target === osScheme ? 'system' : target)
  }

  return {
    preference,
    resolvedTheme: resolvedThemeRef,
    setTheme,
    toggleTheme,
  }
}
