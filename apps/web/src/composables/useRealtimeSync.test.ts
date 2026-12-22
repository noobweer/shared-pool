import { QueryClient } from '@tanstack/vue-query'
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { effectScope, ref } from 'vue'
import { useRealtimeSync } from './useRealtimeSync'

class FakeEventSource {
  static CLOSED = 2
  static instances: FakeEventSource[] = []

  url: string
  readyState = 1
  closed = false
  listeners = new Map<string, Array<() => void>>()

  constructor(url: string) {
    this.url = url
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

describe('useRealtimeSync', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    FakeEventSource.instances = []
    vi.stubGlobal('window', {})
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

    es.emit('items.changed')
    es.emit('items.changed')
    expect(invalidateSpy).not.toHaveBeenCalled()

    vi.advanceTimersByTime(160)
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['items'] })
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['canvas-items'] })

    // Simulate transient error followed by open -> triggers full resync invalidation.
    invalidateSpy.mockClear()
    es.emit('error')
    es.emit('open')
    vi.advanceTimersByTime(160)
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['sections'] })
    expect(invalidateSpy).toHaveBeenCalledWith({ queryKey: ['spaces'] })

    // Disposing closes stream.
    scope.stop()
    expect(es.closed).toBe(true)
  })
})
