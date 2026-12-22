import type { Item, Section } from '@shared-pool/api-client'

export const DEFAULT_CARD_W = 280
export const EST_CARD_H = 220
export const CARD_CENTER_OFFSET_Y = 80
export const SECTION_HEADER_H = 40
export const MIN_SECTION_W = 280
export const MIN_SECTION_H = 200

export interface Rect2D {
  x: number
  y: number
  w: number
  h: number
}

export interface SectionRect {
  x: number
  y: number
  width: number
  height: number
}

export interface ItemRect {
  x: number
  y: number
  w: number
  sectionId: string | null
}

export function clampZoom(z: number): number {
  return Math.min(Math.max(z, 0.2), 2.5)
}

export function normalizeWheelDelta(delta: number, mode: number): number {
  if (mode === 1) return delta * 16 // DOM_DELTA_LINE (Firefox)
  if (mode === 2) return delta * 400 // DOM_DELTA_PAGE
  return delta
}

export function loadSavedCamera(spaceId: string): { x: number; y: number; z: number } {
  try {
    const raw = localStorage.getItem(`sp-cam:${spaceId}`)
    if (raw) {
      const parsed = JSON.parse(raw) as { x: number; y: number; z: number }
      if (Number.isFinite(parsed.x) && Number.isFinite(parsed.y) && Number.isFinite(parsed.z)) {
        return { x: parsed.x, y: parsed.y, z: clampZoom(parsed.z) }
      }
    }
  } catch {
    // ignore storage failures
  }
  return { x: 60, y: 96, z: 1 }
}

export function saveCamera(spaceId: string, x: number, y: number, z: number): void {
  try {
    localStorage.setItem(
      `sp-cam:${spaceId}`,
      JSON.stringify({ x: Math.round(x), y: Math.round(y), z: Number(z.toFixed(3)) }),
    )
  } catch {
    // ignore storage failures
  }
}

export function computeFitCamera(
  vpWidth: number,
  vpHeight: number,
  sections: SectionRect[],
  items: ItemRect[],
): { x: number; y: number; z: number } {
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity

  for (const r of sections) {
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y - 36)
    maxX = Math.max(maxX, r.x + r.width)
    maxY = Math.max(maxY, r.y + r.height)
  }
  for (const r of items) {
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.w)
    maxY = Math.max(maxY, r.y + EST_CARD_H + 40)
  }

  if (!Number.isFinite(minX)) {
    return { x: vpWidth < 640 ? 24 : 60, y: 96, z: 1 }
  }

  const padX = vpWidth < 640 ? 24 : 88
  const padTop = 84
  const padBottom = 88
  const availW = Math.max(160, vpWidth - padX * 2)
  const availH = Math.max(160, vpHeight - padTop - padBottom)
  const contentW = Math.max(200, maxX - minX)
  const contentH = Math.max(200, maxY - minY)
  const nextZ = clampZoom(Math.min(availW / contentW, availH / contentH, 1.05))
  return {
    z: nextZ,
    x: padX + (availW - contentW * nextZ) / 2 - minX * nextZ,
    y: padTop + (availH - contentH * nextZ) / 2 - minY * nextZ,
  }
}

export function findContainingSection(
  sections: Section[],
  getRect: (sec: Section) => SectionRect,
  cx: number,
  cy: number,
): Section | null {
  for (let i = sections.length - 1; i >= 0; i--) {
    const sec = sections[i]
    if (!sec) continue
    const r = getRect(sec)
    if (cx >= r.x && cx <= r.x + r.width && cy >= r.y && cy <= r.y + r.height) {
      return sec
    }
  }
  return null
}

export function itemMatchesSearch(it: Item, term: string): boolean {
  const q = term.trim().toLowerCase()
  if (!q) return true
  const hay =
    `${it.title} ${it.user_note} ${it.user_note_en} ${it.domain} ${(it.tags ?? []).join(' ')}`.toLowerCase()
  return hay.includes(q)
}
