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
      '/?space=desk22&view=canvas&kind=image&tag=ui&tag=go&q=grid&item=pool:abc123&invite=INV99',
    )
    vi.stubGlobal('window', win)

    const opened: string[] = []
    const store = reactive({
      activeSpaceId: 'all',
      viewMode: 'list' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'image',
      activeTags: [] as string[],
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
    expect(store.activeTags).toEqual(['ui', 'go'])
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
      activeTags: [] as string[],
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
    store.setViewMode('list')
    await nextTick()
    expect(win.pushCalls.length).toBe(1)
    expect(win.href).toContain('space=desk22')
    expect(win.href).toContain('invite=KEEP')

    // Filter changes must use replaceState, NOT pushState.
    store.activeKind = 'youtube'
    store.activeTags = ['go', 'design']
    store.searchQuery = 'concurrency'
    await nextTick()
    expect(win.pushCalls.length).toBe(1)
    expect(win.replaceCalls.length).toBeGreaterThanOrEqual(1)
    expect(win.href).toContain('kind=youtube')
    expect(win.href).toContain('tag=go')
    expect(win.href).toContain('tag=design')
    expect(win.href).toContain('q=concurrency')

    // Browser Back (popstate) resets filters and space cleanly without pushing back.
    win.navigatePop('/')
    await nextTick()
    expect(store.activeSpaceId).toBe('all')
    expect(store.viewMode).toBe('list')
    expect(store.activeKind).toBe('all')
    expect(store.activeTags).toEqual([])
    expect(store.searchQuery).toBe('')
    expect(win.pushCalls.length).toBe(1)

    scope.stop()
  })

  it('falls back to all spaces and strips unmatched ?space= from the URL', async () => {
    const win = createMockWindow('/?space=missing99&view=canvas&invite=INV1')
    vi.stubGlobal('window', win)

    const store = reactive({
      activeSpaceId: 'sp-uuid-2',
      viewMode: 'canvas' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'image',
      activeTags: [] as string[],
      searchQuery: '',
      selectSpace(id: string) {
        this.activeSpaceId = id
        if (id === 'all' && this.viewMode === 'canvas') this.viewMode = 'list'
      },
      setViewMode(mode: 'list' | 'canvas') {
        if (mode === 'canvas' && this.activeSpaceId === 'all') {
          this.viewMode = 'list'
          return
        }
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

    expect(store.activeSpaceId).toBe('all')
    expect(store.viewMode).toBe('list')
    expect(win.href).toBe('/?invite=INV1')
    expect(win.pushCalls).toEqual([])
    expect(win.replaceCalls.length).toBe(1)

    scope.stop()
  })

  it('omits kind, tag, and q in canvas view and restores them when switching back to list', async () => {
    const win = createMockWindow('/?space=desk22&kind=image&tag=ui&q=grid')
    vi.stubGlobal('window', win)

    const store = reactive({
      activeSpaceId: 'all',
      viewMode: 'list' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'image',
      activeTags: [] as string[],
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

    expect(win.href).toBe('/?space=desk22&kind=image&tag=ui&q=grid')

    store.setViewMode('canvas')
    await nextTick()
    expect(win.href).toBe('/?space=desk22&view=canvas')

    // Filter mutations while on canvas keep canvas URL free of library filters.
    store.searchQuery = 'layout'
    await nextTick()
    expect(win.href).toBe('/?space=desk22&view=canvas')

    store.setViewMode('list')
    await nextTick()
    expect(win.href).toBe('/?space=desk22&kind=image&tag=ui&q=layout')

    scope.stop()
  })

  it('normalizes, deduplicates, and caps ?tag= query params at 10', async () => {
    const query = [
      'tag=UI',
      'tag=%23ui',
      'tag=%20%23%23UI%20',
      'tag=',
      'tag=%20%20',
      'tag=%23',
      'tag=design',
      'tag=Go',
      'tag=vue',
      'tag=ts',
      'tag=css',
      'tag=a11y',
      'tag=motion',
      'tag=layout',
      'tag=canvas',
      'tag=overflow1',
      'tag=overflow2',
    ].join('&')
    const win = createMockWindow(`/?${query}`)
    vi.stubGlobal('window', win)

    const store = reactive({
      activeSpaceId: 'all',
      viewMode: 'list' as 'list' | 'canvas',
      activeKind: 'all' as 'all' | 'image',
      activeTags: [] as string[],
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

    expect(store.activeTags).toEqual([
      'ui',
      'design',
      'go',
      'vue',
      'ts',
      'css',
      'a11y',
      'motion',
      'layout',
      'canvas',
    ])
    expect(store.activeTags).toHaveLength(10)

    scope.stop()
  })
})
