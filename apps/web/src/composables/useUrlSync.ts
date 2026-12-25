import type { Space } from '@shared-pool/api-client'
import { type Ref, nextTick, onScopeDispose, watch } from 'vue'
import { normalizeFilterTags, type ItemKindFilter, type ViewMode } from '@/stores/app'

interface UrlSyncStore {
  activeSpaceId: string
  viewMode: ViewMode
  activeKind: ItemKindFilter
  activeTags: string[]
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
  let applySeq = 0

  function applyFromUrl() {
    if (typeof window === 'undefined') return
    const seq = ++applySeq
    applyingFromUrl = true
    let stripInvalidSpace = false
    const params = new URLSearchParams(window.location.search)
    const spaceParam = params.get('space')
    if (spaceParam) {
      if (spaceParam === 'all') {
        store.selectSpace('all')
      } else {
        const match = spaces.value.find((s) => s.id === spaceParam || s.short_id === spaceParam)
        if (match) {
          store.selectSpace(match.id)
        } else {
          store.selectSpace('all')
          stripInvalidSpace = true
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
    store.activeTags = normalizeFilterTags(params.getAll('tag'))
    store.searchQuery = params.get('q') || ''

    const itemParam = params.get('item')?.trim()
    if (itemParam && store.openItem) {
      store.openItem(itemParam.replace(/^pool:/i, ''))
    }
    // Keep applyingFromUrl active until Vue flushes watchers triggered by the mutations above.
    void nextTick(() => {
      if (seq === applySeq) {
        applyingFromUrl = false
        if (stripInvalidSpace) {
          syncToUrl(false)
        }
      }
    })
  }

  function syncToUrl(push = false) {
    if (typeof window === 'undefined' || !enabled.value || applyingFromUrl) return
    const currentParams = new URLSearchParams(window.location.search)
    const params = new URLSearchParams(window.location.search)
    if (store.activeSpaceId && store.activeSpaceId !== 'all') {
      const sp = spaces.value.find((s) => s.id === store.activeSpaceId)
      params.set('space', sp?.short_id ?? store.activeSpaceId)
    } else {
      params.delete('space')
    }
    const isCanvas = store.viewMode === 'canvas' && store.activeSpaceId !== 'all'
    if (isCanvas) {
      params.set('view', 'canvas')
      params.delete('kind')
      params.delete('tag')
      params.delete('q')
    } else {
      params.delete('view')
      if (store.activeKind !== 'all') params.set('kind', store.activeKind)
      else params.delete('kind')
      params.delete('tag')
      for (const tag of store.activeTags) {
        params.append('tag', tag)
      }
      if (store.searchQuery.trim()) params.set('q', store.searchQuery.trim())
      else params.delete('q')
    }

    // Compare canonical query strings so percent-encoding differences don't create duplicate entries.
    if (params.toString() === currentParams.toString()) return
    const next = params.toString()
    const url = `${window.location.pathname}${next ? `?${next}` : ''}${window.location.hash}`
    if (push) {
      window.history.pushState(window.history.state, '', url)
    } else {
      window.history.replaceState(window.history.state, '', url)
    }
  }

  let initialUrlApplied = false

  function onPopState() {
    if (!enabled.value || spaces.value.length === 0) return
    applyFromUrl()
  }

  if (typeof window !== 'undefined') {
    window.addEventListener('popstate', onPopState)
    onScopeDispose(() => {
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
    () => [store.activeKind, store.activeTags.join('\u0000'), store.searchQuery] as const,
    () => syncToUrl(false),
  )

  return { applyFromUrl, syncToUrl }
}
