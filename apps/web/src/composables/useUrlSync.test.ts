import type { Space } from '@shared-pool/api-client'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, reactive, ref } from 'vue'
import { useUrlSync } from './useUrlSync'

const SPACES: Space[] = [
  {
    id: 'sp-uuid-1',
    short_id: 'inbox1',
    name: 'Inbox',
    icon: 'inbox',
    is_inbox: true,
    visibility: 'private',
    sort_order: 0,
    item_count: 1,
    unplaced_count: 1,
    created_at: '2026-01-01T00:00:00Z',
  },
  {
    id: 'sp-uuid-2',
    short_id: 'desk22',
    name: 'Desktop Design',
    icon: 'monitor',
    is_inbox: false,
    visibility: 'private',
    sort_order: 1,
    item_count: 2,
    unplaced_count: 0,
    created_at: '2026-01-01T00:00:00Z',
  },
]

function createMockWindow(initialUrl: string) {
  let current = new URL(initialUrl, 'https://pool.example')
  const pushCalls: string[] = []
  const replaceCalls: string[] = []
  const listeners = new Map<string, Set<() => void>>()

  const win = {
    location: {
      get pathname() {
        return current.pathname
      },
      get search() {
        return current.search
      },
      get hash() {
        return current.hash
      },
      get origin() {
        return current.origin
      },
    },
    history: {
      state: null as unknown,
      pushState(_state: unknown, _title: string, url: string) {
        current = new URL(url, 'https://pool.example')
        pushCalls.push(`${current.pathname}${current.search}${current.hash}`)
      },
      replaceState(_state: unknown, _title: string, url: string) {
        current = new URL(url, 'https://pool.example')
        replaceCalls.push(`${current.pathname}${current.search}${current.hash}`)
      },
    },
    addEventListener(type: string, fn: () => void) {
      if (!listeners.has(type)) listeners.set(type, new Set())
      listeners.get(type)!.add(fn)
    },
    removeEventListener(type: string, fn: () => void) {
      listeners.get(type)?.delete(fn)
    },
    navigatePop(url: string) {
      current = new URL(url, 'https://pool.example')
      for (const fn of listeners.get('popstate') ?? []) fn()
    },
    pushCalls,
    replaceCalls,
    get href() {
      return `${current.pathname}${current.search}${current.hash}`
    },
  }
  return win
}

describe('useUrlSync', () => {
  beforeEach(() => {
    vi.restoreAllMocks()
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('applies initial URL params once, preserves ?invite=, and opens ?item= deep link', async () => {
    const win = createMockWindow(
      '/?space=desk22&view=canvas&kind=image&tag=ui&q=grid&item=pool:abc123&invite=INV99',
    )
    vi.stubGlobal('window', win)

    const opened: string[] = []
    const store = reactive({
      activeSpaceId: 'all',
      viewMode: 'list' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'image',
      activeTag: null as string | null,
      searchQuery: '',
      selectSpace(id: string) {
        this.activeSpaceId = id
      },
      setViewMode(mode: 'list' | 'canvas') {
        this.viewMode = mode
      },
      openItem(r: string) {
        opened.push(r)
      },
    })

    const spaces = ref<Space[]>([])
    const enabled = ref(true)
    const scope = effectScope()
    scope.run(() => {
      useUrlSync(store, spaces, enabled)
    })

    // Spaces arrive -> applyFromUrl runs once without pushing duplicate history entries.
    spaces.value = [...SPACES]
    await nextTick()
    await nextTick()

    expect(store.activeSpaceId).toBe('sp-uuid-2')
    expect(store.viewMode).toBe('canvas')
    expect(store.activeKind).toBe('image')
    expect(store.activeTag).toBe('ui')
    expect(store.searchQuery).toBe('grid')
    expect(opened).toEqual(['abc123'])
    expect(win.pushCalls).toEqual([])
    expect(win.href).toContain('invite=INV99')

    scope.stop()
  })

  it('uses pushState for space/view changes, replaceState for filters, and restores on popstate', async () => {
    const win = createMockWindow('/?invite=KEEP')
    vi.stubGlobal('window', win)

    const store = reactive({
      activeSpaceId: 'all',
      viewMode: 'list' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'youtube',
      activeTag: null as string | null,
      searchQuery: '',
      selectSpace(id: string) {
        this.activeSpaceId = id
      },
      setViewMode(mode: 'list' | 'canvas') {
        this.viewMode = mode
      },
    })

    const spaces = ref<Space[]>([])
    const enabled = ref(true)
    const scope = effectScope()
    scope.run(() => {
      useUrlSync(store, spaces, enabled)
    })

    spaces.value = [...SPACES]
    await nextTick()
    await nextTick()

    store.selectSpace('sp-uuid-2')
    store.setViewMode('canvas')
    await nextTick()
    expect(win.pushCalls.length).toBe(1)
    expect(win.href).toContain('space=desk22')
    expect(win.href).toContain('view=canvas')
    expect(win.href).toContain('invite=KEEP')

    // Filter changes must use replaceState, NOT pushState.
    store.activeKind = 'youtube'
    store.activeTag = 'go'
    store.searchQuery = 'concurrency'
    await nextTick()
    expect(win.pushCalls.length).toBe(1)
    expect(win.replaceCalls.length).toBeGreaterThanOrEqual(1)
    expect(win.href).toContain('kind=youtube')
    expect(win.href).toContain('tag=go')
    expect(win.href).toContain('q=concurrency')

    // Browser Back (popstate) resets filters and space cleanly without pushing back.
    win.navigatePop('/')
    await nextTick()
    expect(store.activeSpaceId).toBe('all')
    expect(store.viewMode).toBe('list')
    expect(store.activeKind).toBe('all')
    expect(store.activeTag).toBeNull()
    expect(store.searchQuery).toBe('')
    expect(win.pushCalls.length).toBe(1)

    scope.stop()
  })
})
