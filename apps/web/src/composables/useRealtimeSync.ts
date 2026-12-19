import type { QueryClient } from '@tanstack/vue-query'
import { type Ref, onScopeDispose, watch } from 'vue'
import { API_BASE_URL, api } from '@/lib/api'

type RealtimeTopic = 'items.changed' | 'spaces.changed' | 'sections.changed'

const TOPIC_QUERY_KEYS: Record<RealtimeTopic, readonly string[]> = {
  'items.changed': ['items', 'canvas-items', 'item', 'tags', 'spaces'],
  'spaces.changed': ['spaces', 'items', 'canvas-items', 'tags'],
  'sections.changed': ['sections', 'canvas-items'],
}

const ALL_KEYS = ['items', 'canvas-items', 'item', 'spaces', 'tags', 'sections'] as const

const HIDDEN_DISCONNECT_MS = 15_000
const BACKOFF_BASE_MS = 1_500
const BACKOFF_MAX_MS = 30_000

function clearTimer(timer: ReturnType<typeof setTimeout> | null) {
  if (timer !== null) clearTimeout(timer)
}

/**
 * Maintains a quiet SSE subscription to `/api/v1/events` while authenticated.
 * - Debounces targeted TanStack Query invalidations (150ms)
 * - Recovers from transient 502/503/429 CLOSED states with capped exponential backoff
 * - Detects session expiry (401) and invokes onAuthInvalid instead of looping
 * - Releases the stream when the tab stays hidden (>15s) and resyncs when visible again
 */
export function useRealtimeSync(
  enabled: Ref<boolean>,
  queryClient: QueryClient,
  options?: { onAuthInvalid?: () => void },
) {
  let source: EventSource | null = null
  let debounceTimer: ReturnType<typeof setTimeout> | null = null
  let reconnectTimer: ReturnType<typeof setTimeout> | null = null
  let hiddenTimer: ReturnType<typeof setTimeout> | null = null
  let hadError = false
  let reconnectAttempts = 0
  let pausedForHidden = false
  let probingAuth = false
  const pendingKeys = new Set<string>()

  function flushInvalidations() {
    debounceTimer = null
    if (pendingKeys.size === 0) return
    const keys = Array.from(pendingKeys)
    pendingKeys.clear()
    for (const key of keys) {
      queryClient.invalidateQueries({ queryKey: [key] })
    }
  }

  function scheduleKeys(keys: readonly string[]) {
    for (const key of keys) {
      pendingKeys.add(key)
    }
    if (debounceTimer !== null) return
    debounceTimer = setTimeout(flushInvalidations, 150)
  }

  function closeStream() {
    if (source) {
      source.close()
      source = null
    }
  }

  function disconnect() {
    closeStream()
    clearTimer(debounceTimer)
    clearTimer(reconnectTimer)
    clearTimer(hiddenTimer)
    debounceTimer = null
    reconnectTimer = null
    hiddenTimer = null
    pendingKeys.clear()
    hadError = false
    reconnectAttempts = 0
    pausedForHidden = false
    probingAuth = false
  }

  function scheduleReconnect() {
    if (!enabled.value || pausedForHidden || reconnectTimer !== null) return
    const exp = Math.min(BACKOFF_MAX_MS, BACKOFF_BASE_MS * 2 ** reconnectAttempts)
    const jitter = Math.round(Math.random() * 500)
    reconnectAttempts = Math.min(reconnectAttempts + 1, 6)
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null
      if (enabled.value && !pausedForHidden) {
        connect()
      }
    }, exp + jitter)
  }

  async function handleClosedStream() {
    closeStream()
    if (!enabled.value || pausedForHidden || probingAuth) return
    probingAuth = true
    try {
      const { response } = await api.GET('/api/v1/auth/me')
      if (response.status === 401) {
        options?.onAuthInvalid?.()
        return
      }
    } catch {
      // Network offline or server restarting — retry with backoff.
    } finally {
      probingAuth = false
    }
    scheduleReconnect()
  }

  function connect() {
    if (
      typeof window === 'undefined' ||
      typeof EventSource === 'undefined' ||
      !enabled.value ||
      pausedForHidden ||
      source
    ) {
      return
    }

    clearTimer(reconnectTimer)
    reconnectTimer = null

    const url = API_BASE_URL ? `${API_BASE_URL}/api/v1/events` : '/api/v1/events'
    const es = new EventSource(url, { withCredentials: true })

    es.addEventListener('open', () => {
      reconnectAttempts = 0
      if (hadError) {
        hadError = false
        scheduleKeys(ALL_KEYS)
      }
    })

    es.addEventListener('error', () => {
      hadError = true
      if (es.readyState === EventSource.CLOSED) {
        void handleClosedStream()
      }
    })

    const topics: RealtimeTopic[] = ['items.changed', 'spaces.changed', 'sections.changed']
    for (const topic of topics) {
      es.addEventListener(topic, () => {
        scheduleKeys(TOPIC_QUERY_KEYS[topic])
      })
    }

    source = es
  }

  function onVisibilityChange() {
    if (!enabled.value) return
    if (document.visibilityState === 'hidden') {
      clearTimer(hiddenTimer)
      hiddenTimer = setTimeout(() => {
        hiddenTimer = null
        if (document.visibilityState === 'hidden') {
          pausedForHidden = true
          closeStream()
          clearTimer(reconnectTimer)
          reconnectTimer = null
        }
      }, HIDDEN_DISCONNECT_MS)
      return
    }

    clearTimer(hiddenTimer)
    hiddenTimer = null
    if (pausedForHidden) {
      pausedForHidden = false
      hadError = true
      connect()
    } else if (!source && reconnectTimer === null) {
      connect()
    }
  }

  if (typeof document !== 'undefined') {
    document.addEventListener('visibilitychange', onVisibilityChange)
  }

  watch(
    enabled,
    (active) => {
      if (active) {
        pausedForHidden = typeof document !== 'undefined' && document.visibilityState === 'hidden'
        connect()
      } else {
        disconnect()
      }
    },
    { immediate: true },
  )

  onScopeDispose(() => {
    if (typeof document !== 'undefined') {
      document.removeEventListener('visibilitychange', onVisibilityChange)
    }
    disconnect()
  })
}
