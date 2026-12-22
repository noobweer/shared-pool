import { afterEach, describe, expect, it, vi } from 'vitest'

describe('shortcuts', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
    vi.resetModules()
  })

  it('returns Mac symbols on Apple platforms', async () => {
    vi.stubGlobal('navigator', { platform: 'MacIntel', userAgent: 'Mozilla/5.0 Macintosh' })
    const mod = await import('./shortcuts')
    expect(mod.IS_APPLE_PLATFORM).toBe(true)
    expect(mod.SEARCH_SHORTCUT).toBe('⌘K')
    expect(mod.PASTE_SHORTCUT).toBe('⌘V')
  })

  it('returns Ctrl labels on Windows/Linux', async () => {
    vi.stubGlobal('navigator', { platform: 'Linux x86_64', userAgent: 'Mozilla/5.0 X11; Linux' })
    const mod = await import('./shortcuts')
    expect(mod.IS_APPLE_PLATFORM).toBe(false)
    expect(mod.SEARCH_SHORTCUT).toBe('Ctrl+K')
    expect(mod.PASTE_SHORTCUT).toBe('Ctrl+V')
  })
})
