import type { Item } from '@shared-pool/api-client'
import { beforeEach, describe, expect, it, vi } from 'vitest'
import {
  clampZoom,
  computeFitCamera,
  findContainingSection,
  itemMatchesSearch,
  loadSavedCamera,
  normalizeWheelDelta,
  saveCamera,
} from './canvasMath'

describe('canvasMath', () => {
  beforeEach(() => {
    const store = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      getItem: (k: string) => store.get(k) ?? null,
      setItem: (k: string, v: string) => store.set(k, v),
      removeItem: (k: string) => store.delete(k),
    })
  })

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

  it('persists and validates saved camera state', () => {
    saveCamera('space-1', 120.4, -40.7, 9)
    expect(loadSavedCamera('space-1')).toEqual({ x: 120, y: -41, z: 2.5 })

    localStorage.setItem('sp-cam:bad-json', '{broken')
    expect(loadSavedCamera('bad-json')).toEqual({ x: 60, y: 96, z: 1 })

    localStorage.setItem('sp-cam:nan', JSON.stringify({ x: null, y: 0, z: 1 }))
    expect(loadSavedCamera('nan')).toEqual({ x: 60, y: 96, z: 1 })
  })

  it('computes default camera for empty canvas (desktop and mobile) and fits content bounds', () => {
    expect(computeFitCamera(1200, 800, [], [])).toEqual({ x: 60, y: 96, z: 1 })
    expect(computeFitCamera(390, 844, [], [])).toEqual({ x: 24, y: 96, z: 1 })

    const hugeFit = computeFitCamera(800, 600, [{ x: 0, y: 0, width: 10000, height: 8000 }], [])
    expect(hugeFit.z).toBe(0.2)
  })

  it('finds top-most containing section and returns null outside', () => {
    const sections = [
      { id: 's1', x: 0, y: 0, width: 400, height: 400 },
      { id: 's2', x: 100, y: 100, width: 200, height: 200 },
    ] as Parameters<typeof findContainingSection>[0]
    expect(findContainingSection(sections, (s) => s, 150, 150)?.id).toBe('s2')
    expect(findContainingSection(sections, (s) => s, 100, 100)?.id).toBe('s2')
    expect(findContainingSection(sections, (s) => s, 900, 900)).toBeNull()
    expect(findContainingSection([], (s) => s, 10, 10)).toBeNull()
  })

  it('matches items case-insensitively across title, notes, domain, and tags', () => {
    const item = {
      title: 'Minimal Dashboard',
      user_note: 'Классная сетка',
      user_note_en: 'Great Grid',
      domain: 'dribbble.com',
      tags: ['ui', 'bento'],
    } as Item
    expect(itemMatchesSearch(item, '')).toBe(true)
    expect(itemMatchesSearch(item, '  DASHBOARD  ')).toBe(true)
    expect(itemMatchesSearch(item, 'СЕТКА')).toBe(true)
    expect(itemMatchesSearch(item, 'GREAT GRID')).toBe(true)
    expect(itemMatchesSearch(item, 'DRIBBBLE')).toBe(true)
    expect(itemMatchesSearch(item, 'BENTO')).toBe(true)
    expect(itemMatchesSearch(item, 'NONEXISTENT')).toBe(false)
  })
})
