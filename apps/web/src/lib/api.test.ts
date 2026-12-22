import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { resolveMediaUrl, safeHttpUrl } from './api'

describe('api URL helpers', () => {
  beforeEach(() => {
    vi.stubGlobal('window', { location: { origin: 'https://pool.example.com' } })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('blocks data:, javascript:, and scheme-relative // URLs in resolveMediaUrl', () => {
    expect(resolveMediaUrl('data:image/svg+xml,<svg/>')).toBe('')
    expect(resolveMediaUrl('javascript:alert(1)')).toBe('')
    expect(resolveMediaUrl('//evil.example/a.png')).toBe('')
    expect(resolveMediaUrl('  ')).toBe('')
    expect(resolveMediaUrl('/media/2026/01/abc.webp')).toBe('/media/2026/01/abc.webp')
    expect(resolveMediaUrl('media/2026/01/abc.webp')).toBe('/media/2026/01/abc.webp')
    expect(resolveMediaUrl('https://cdn.example.com/a.webp')).toBe('https://cdn.example.com/a.webp')
    expect(resolveMediaUrl('blob:https://app.example/123')).toBe('blob:https://app.example/123')
  })

  it('allows only http and https URLs in safeHttpUrl', () => {
    expect(safeHttpUrl('javascript:alert(1)')).toBe('')
    expect(safeHttpUrl('data:text/html,<script/>')).toBe('')
    expect(safeHttpUrl('https://example.com/path')).toBe('https://example.com/path')
    expect(safeHttpUrl('http://localhost:8080/')).toBe('http://localhost:8080/')
  })
})
