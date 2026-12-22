import { QueryClient } from '@tanstack/vue-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, nextTick, ref } from 'vue'
import { useRealtimeSync } from './useRealtimeSync'

const mockApiGet = vi.fn()

vi.mock('@/lib/api', () => ({
  API_BASE_URL: '',
  api: {
    GET: (...args: unknown[]) => mockApiGet(...args),
  },
}))

class FakeEventSource {
  static CLOSED = 2
  static instances: FakeEventSource[] = []

  url: string
  options: unknown
  readyState = 1
  closed = false
  listeners = new Map<string, Array<() => void>>()

  constructor(url: string, options?: unknown) {
    this.url = url
    this.options = options
    FakeEventSource.instances.push(this)
  }

  addEventListener(type: string, cb: () => void) {
    const arr = this.listeners.get(type) ?? []
    arr.push(cb)
    this.listeners.set(type, arr)
  }

  emit(type: string) {
    for (const cb of this.listeners.get(type) ?? []) cb()
  }

  close() {
    this.closed = true
    this.readyState = FakeEventSource.CLOSED
  }
}

class FakeDocument extends EventTarget {
  visibilityState: 'visible' | 'hidden' = 'visible'
}

describe('useRealtimeSync', () => {
  let doc: FakeDocument

  beforeEach(() => {
    vi.useFakeTimers()
    mockApiGet.mockReset()
    FakeEventSource.instances = []
    doc = new FakeDocument()
    vi.stubGlobal('window', {})
    vi.stubGlobal('document', doc)
    vi.stubGlobal('EventSource', FakeEventSource)
  })

  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('debounces topic invalidations and resyncs missed events on reconnect', () => {
    const queryClient = new QueryClient()
    const invalidateSpy = vi.spyOn(queryClient, 'invalidateQueries')
    const enabled = ref(true)
    const scope = effectScope()

    scope.run(() => {
      useRealtimeSync(enabled, queryClient)
    })

    expect(FakeEventSource.instances).toHaveLength(1)
    const es = FakeEventSource.instances[0]!
    expect(es.options).toEqual({ withCredentials: true })

    es.emit('items.changed')
    es.emit('items.changed')
    expect(invalidateSpy).not.toHaveBeenCalled()

    vi.advanceTimersByTime(160)
    for (const key of ['items', 'canvas-items', 'item', 'tags', 'spaces']) {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: [key] })
    }

    invalidateSpy.mockClear()
    es.emit('error')
    es.emit('open')
    vi.advanceTimersByTime(160)
    for (const key of ['items', 'canvas-items', 'item', 'spaces', 'tags', 'sections']) {
      expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: [key] })
    }

    scope.stop()
    expect(es.closed).toBe(true)
  })

  it('calls onAuthInvalid on 401 after closed stream and ignores stale probe after disconnect', async () => {
    const queryClient = new QueryClient()
    const onAuthInvalid = vi.fn()
    const enabled = ref(true)
    const scope = effectScope()

    scope.run(() => {
      useRealtimeSync(enabled, queryClient, { onAuthInvalid })
    })

    const es1 = FakeEventSource.instances[0]!
    let resolveProbe!: (v: unknown) => void
    mockApiGet.mockReturnValueOnce(
      new Promise((res) => {
        resolveProbe = res
      }),
    )

    es1.readyState = FakeEventSource.CLOSED
    es1.emit('error')

    // Toggle off before auth probe resolves -> generation bump must cancel stale 401 callback.
    enabled.value = false
    await nextTick()
    resolveProbe({ response: { status: 401 } })
    await Promise.resolve()
    await Promise.resolve()
    expect(onAuthInvalid).not.toHaveBeenCalled()

    // Re-enable and receive a fresh 401 -> onAuthInvalid MUST fire.
    enabled.value = true
    await nextTick()
    const es2 = FakeEventSource.instances[1]!
    mockApiGet.mockResolvedValueOnce({ response: { status: 401 } })
    es2.readyState = FakeEventSource.CLOSED
    es2.emit('error')
    await Promise.resolve()
    await Promise.resolve()
    expect(onAuthInvalid).toHaveBeenCalledTimes(1)

    scope.stop()
  })

  it('pauses stream after 15s hidden and resyncs on return', () => {
    const queryClient = new QueryClient()
    const invalidateSpy = vi.spyOn(queryClient, 'invalidateQueries')
    const enabled = ref(true)
    const scope = effectScope()

    scope.run(() => {
      useRealtimeSync(enabled, queryClient)
    })

    const es1 = FakeEventSource.instances[0]!
    doc.visibilityState = 'hidden'
    doc.dispatchEvent(new Event('visibilitychange'))

    vi.advanceTimersByTime(14_999)
    expect(es1.closed).toBe(false)

    vi.advanceTimersByTime(2)
    expect(es1.closed).toBe(true)

    doc.visibilityState = 'visible'
    doc.dispatchEvent(new Event('visibilitychange'))
    expect(FakeEventSource.instances).toHaveLength(2)

    const es2 = FakeEventSource.instances[1]!
    es2.emit('open')
    vi.advanceTimersByTime(160)
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['items'] })

    scope.stop()
  })
})
