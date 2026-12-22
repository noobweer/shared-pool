import type { Item } from '@shared-pool/api-client'
import { describe, expect, it } from 'vitest'
import {
  clampZoom,
  computeFitCamera,
  findContainingSection,
  itemMatchesSearch,
  normalizeWheelDelta,
} from './canvasMath'

describe('canvasMath', () => {
  it('clamps zoom within [0.2, 2.5]', () => {
    expect(clampZoom(0.05)).toBe(0.2)
    expect(clampZoom(1)).toBe(1)
    expect(clampZoom(5)).toBe(2.5)
  })

  it('normalizes wheel delta by DOM deltaMode', () => {
    expect(normalizeWheelDelta(3, 0)).toBe(3)
    expect(normalizeWheelDelta(3, 1)).toBe(48)
    expect(normalizeWheelDelta(2, 2)).toBe(800)
  })

  it('computes default camera for empty canvas and fits content bounds', () => {
    expect(computeFitCamera(1200, 800, [], [])).toEqual({ x: 60, y: 96, z: 1 })
    const fit = computeFitCamera(1200, 800, [{ x: 100, y: 100, width: 400, height: 300 }], [])
    expect(fit.z).toBeGreaterThanOrEqual(0.2)
    expect(fit.z).toBeLessThanOrEqual(1.05)
    expect(Number.isFinite(fit.x)).toBe(true)
    expect(Number.isFinite(fit.y)).toBe(true)
  })

  it('finds top-most containing section', () => {
    const sections = [
      { id: 's1', x: 0, y: 0, width: 400, height: 400 },
      { id: 's2', x: 100, y: 100, width: 200, height: 200 },
    ] as Parameters<typeof findContainingSection>[0]
    const hit = findContainingSection(sections, (s) => s, 150, 150)
    expect(hit?.id).toBe('s2')
    expect(findContainingSection(sections, (s) => s, 900, 900)).toBeNull()
  })

  it('matches items case-insensitively across title, notes, domain, and tags', () => {
    const item = {
      title: 'Minimal Dashboard',
      user_note: 'Классная сетка',
      user_note_en: 'great grid',
      domain: 'dribbble.com',
      tags: ['ui', 'bento'],
    } as Item
    expect(itemMatchesSearch(item, '')).toBe(true)
    expect(itemMatchesSearch(item, 'bento')).toBe(true)
    expect(itemMatchesSearch(item, 'сетка')).toBe(true)
    expect(itemMatchesSearch(item, 'dribbble')).toBe(true)
    expect(itemMatchesSearch(item, 'nonexistent')).toBe(false)
  })
})
