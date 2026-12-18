import { useEventListener, usePreferredDark } from '@vueuse/core'
import { computed, ref } from 'vue'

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

function syncMeta(pref: ThemePreference) {
  const meta = document.querySelector<HTMLMetaElement>('meta[name="color-scheme"]')
  if (!meta) return
  meta.content = pref === 'system' ? 'light dark' : pref
}

export function useTheme() {
  const prefersDark = usePreferredDark()

  const resolvedTheme = computed<'light' | 'dark'>(() => {
    if (preference.value === 'system') {
      return prefersDark.value ? 'dark' : 'light'
    }
    return preference.value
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
    syncMeta(next)
  }

  // Modern Web Guidance 2-state chrome toggle: flips rendered scheme; reverts to system when matching OS
  function toggleTheme() {
    const target = resolvedTheme.value === 'dark' ? 'light' : 'dark'
    const osScheme = prefersDark.value ? 'dark' : 'light'
    setTheme(target === osScheme ? 'system' : target)
  }

  useEventListener(window, 'storage', (e: StorageEvent) => {
    if (e.key === STORAGE_KEY) {
      preference.value = readStored()
      syncMeta(preference.value)
    }
  })

  return {
    preference,
    resolvedTheme,
    setTheme,
    toggleTheme,
  }
}
