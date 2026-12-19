import type { QueryClient } from '@tanstack/vue-query'
import { type Ref, onScopeDispose, watch } from 'vue'
import { API_BASE_URL } from '@/lib/api'

type RealtimeTopic = 'items.changed' | 'spaces.changed' | 'sections.changed'

const TOPIC_QUERY_KEYS: Record<RealtimeTopic, readonly string[]> = {
  'items.changed': ['items', 'canvas-items', 'item', 'tags', 'spaces'],
  'spaces.changed': ['spaces', 'items', 'canvas-items', 'tags'],
  'sections.changed': ['sections', 'canvas-items'],
}

const ALL_KEYS = ['items', 'canvas-items', 'item', 'spaces', 'tags', 'sections'] as const

/**
 * Maintains a quiet SSE subscription to `/api/v1/events` while authenticated and
 * debounces targeted TanStack Query invalidations so saves from the browser
 * extension, Telegram bot, MCP, or background Gemini enrichment appear automatically.
 */
export function useRealtimeSync(enabled: Ref<boolean>, queryClient: QueryClient) {
  let source: EventSource | null = null
  let debounceTimer: ReturnType<typeof setTimeout> | null = null
  let hadError = false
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

  function disconnect() {
    if (source) {
      source.close()
      source = null
    }
    if (debounceTimer !== null) {
      clearTimeout(debounceTimer)
      debounceTimer = null
    }
    pendingKeys.clear()
    hadError = false
  }

  function connect() {
    if (typeof window === 'undefined' || typeof EventSource === 'undefined' || source) return

    const url = API_BASE_URL ? `${API_BASE_URL}/api/v1/events` : '/api/v1/events'
    const es = new EventSource(url, { withCredentials: true })

    es.addEventListener('open', () => {
      if (hadError) {
        hadError = false
        scheduleKeys(ALL_KEYS)
      }
    })

    es.addEventListener('error', () => {
      hadError = true
    })

    const topics: RealtimeTopic[] = ['items.changed', 'spaces.changed', 'sections.changed']
    for (const topic of topics) {
      es.addEventListener(topic, () => {
        scheduleKeys(TOPIC_QUERY_KEYS[topic])
      })
    }

    source = es
  }

  watch(
    enabled,
    (active) => {
      if (active) connect()
      else disconnect()
    },
    { immediate: true },
  )

  onScopeDispose(disconnect)
}
