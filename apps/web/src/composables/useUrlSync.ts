import type { Space } from '@shared-pool/api-client'
import { type Ref, onBeforeUnmount, watch } from 'vue'
import type { ItemKindFilter, ViewMode } from '@/stores/app'

interface UrlSyncStore {
  activeSpaceId: string
  viewMode: ViewMode
  activeKind: ItemKindFilter
  activeTag: string | null
  searchQuery: string
  selectSpace: (id: string) => void
  setViewMode: (mode: ViewMode) => void
  openItem?: (ref: string) => void
}

const VALID_KINDS = new Set<ItemKindFilter>([
  'all',
  'web',
  'pinterest',
  'x',
  'reddit',
  'youtube',
  'image',
])

/**
 * Lightweight History API synchronization without vue-router.
 * Keeps `space`, `view`, `kind`, `tag`, and `q` reflected in the URL while preserving `?invite=`.
 * Uses `pushState` for space/view navigation and `replaceState` for filter refinements.
 */
export function useUrlSync(store: UrlSyncStore, spaces: Ref<Space[]>, enabled: Ref<boolean>) {
  let applyingFromUrl = false

  function applyFromUrl() {
    if (typeof window === 'undefined') return
    applyingFromUrl = true
    try {
      const params = new URLSearchParams(window.location.search)
      const spaceParam = params.get('space')
      if (spaceParam) {
        if (spaceParam === 'all') {
          store.selectSpace('all')
        } else {
          const match = spaces.value.find((s) => s.id === spaceParam || s.short_id === spaceParam)
          if (match) {
            store.selectSpace(match.id)
          }
        }
      } else {
        store.selectSpace('all')
      }
      const viewParam = params.get('view')
      if (viewParam === 'canvas' || viewParam === 'list') {
        store.setViewMode(viewParam)
      } else {
        store.setViewMode('list')
      }
      const kindParam = params.get('kind') as ItemKindFilter | null
      store.activeKind = kindParam && VALID_KINDS.has(kindParam) ? kindParam : 'all'
      store.activeTag = params.get('tag') || null
      store.searchQuery = params.get('q') || ''

      const itemParam = params.get('item')?.trim()
      if (itemParam && store.openItem) {
        store.openItem(itemParam.replace(/^pool:/i, ''))
      }
    } finally {
      applyingFromUrl = false
    }
  }

  function syncToUrl(push = false) {
    if (typeof window === 'undefined' || !enabled.value || applyingFromUrl) return
    const params = new URLSearchParams(window.location.search)
    if (store.activeSpaceId && store.activeSpaceId !== 'all') {
      const sp = spaces.value.find((s) => s.id === store.activeSpaceId)
      params.set('space', sp?.short_id ?? store.activeSpaceId)
    } else {
      params.delete('space')
    }
    if (store.viewMode === 'canvas' && store.activeSpaceId !== 'all') {
      params.set('view', 'canvas')
    } else {
      params.delete('view')
    }
    if (store.activeKind !== 'all') params.set('kind', store.activeKind)
    else params.delete('kind')
    if (store.activeTag) params.set('tag', store.activeTag)
    else params.delete('tag')
    if (store.searchQuery.trim()) params.set('q', store.searchQuery.trim())
    else params.delete('q')

    const next = params.toString()
    const url = `${window.location.pathname}${next ? `?${next}` : ''}${window.location.hash}`
    if (url !== `${window.location.pathname}${window.location.search}${window.location.hash}`) {
      if (push) {
        window.history.pushState(window.history.state, '', url)
      } else {
        window.history.replaceState(window.history.state, '', url)
      }
    }
  }

  let initialUrlApplied = false

  function onPopState() {
    if (!enabled.value || spaces.value.length === 0) return
    applyFromUrl()
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('popstate', onPopState)
    onBeforeUnmount(() => {
      window.removeEventListener('popstate', onPopState)
    })
  }

  watch(
    () => [enabled.value, spaces.value.length] as const,
    ([isEnabled, count]) => {
      if (!isEnabled) {
        initialUrlApplied = false
        return
      }
      if (!initialUrlApplied && count > 0) {
        initialUrlApplied = true
        applyFromUrl()
      }
    },
  )

  watch(
    () => [store.activeSpaceId, store.viewMode] as const,
    () => syncToUrl(true),
  )

  watch(
    () => [store.activeKind, store.activeTag, store.searchQuery] as const,
    () => syncToUrl(false),
  )

  return { applyFromUrl, syncToUrl }
}
