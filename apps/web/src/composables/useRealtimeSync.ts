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
 * - Uses a generation counter to cancel stale async auth probes across disconnects/reconnects
 * - Tracks `needsResync` so missed events during disconnects or hidden tabs always invalidate on reopen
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
  let needsResync = false
  let reconnectAttempts = 0
  let pausedForHidden = false
  let probingAuth = false
  let generation = 0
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
    generation++
    closeStream()
    clearTimer(debounceTimer)
    clearTimer(reconnectTimer)
    clearTimer(hiddenTimer)
    debounceTimer = null
    reconnectTimer = null
    hiddenTimer = null
    pendingKeys.clear()
    needsResync = false
    reconnectAttempts = 0
    pausedForHidden = false
    probingAuth = false
  }

  function scheduleReconnect(gen: number) {
    if (gen !== generation || !enabled.value || pausedForHidden || reconnectTimer !== null) return
    const exp = Math.min(BACKOFF_MAX_MS, BACKOFF_BASE_MS * 2 ** reconnectAttempts)
    const jitter = Math.round(Math.random() * 500)
    reconnectAttempts = Math.min(reconnectAttempts + 1, 6)
    reconnectTimer = setTimeout(() => {
      reconnectTimer = null
      if (gen === generation && enabled.value && !pausedForHidden) {
        connect()
      }
    }, exp + jitter)
  }

  async function handleClosedStream(gen: number) {
    closeStream()
    if (gen !== generation || !enabled.value || pausedForHidden || probingAuth) return
    probingAuth = true
    try {
      const { response } = await api.GET('/api/v1/auth/me')
      if (gen !== generation) return
      if (response.status === 401) {
        options?.onAuthInvalid?.()
        return
      }
    } catch {
      if (gen !== generation) return
      // Network offline or server restarting — retry with backoff.
    } finally {
      if (gen === generation) {
        probingAuth = false
      }
    }
    scheduleReconnect(gen)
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

    const gen = generation
    const url = API_BASE_URL ? `${API_BASE_URL}/api/v1/events` : '/api/v1/events'
    const es = new EventSource(url, { withCredentials: true })

    es.addEventListener('open', () => {
      if (gen !== generation) return
      reconnectAttempts = 0
      if (needsResync) {
        needsResync = false
        scheduleKeys(ALL_KEYS)
      }
    })

    es.addEventListener('error', () => {
      if (gen !== generation) return
      needsResync = true
      if (es.readyState === EventSource.CLOSED) {
        void handleClosedStream(gen)
      }
    })

    const topics: RealtimeTopic[] = ['items.changed', 'spaces.changed', 'sections.changed']
    for (const topic of topics) {
      es.addEventListener(topic, () => {
        if (gen !== generation) return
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
          needsResync = true
          generation++
          closeStream()
          clearTimer(reconnectTimer)
          reconnectTimer = null
          probingAuth = false
        }
      }, HIDDEN_DISCONNECT_MS)
      return
    }

    clearTimer(hiddenTimer)
    hiddenTimer = null
    if (pausedForHidden) {
      pausedForHidden = false
      needsResync = true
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
