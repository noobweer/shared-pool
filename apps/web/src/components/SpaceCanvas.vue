<script setup lang="ts">
import type { Item, Section } from '@shared-pool/api-client'
import { useEventListener, useResizeObserver } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useCopyTag } from '@/composables/useCopyTag'
import { api, resolveMediaUrl } from '@/lib/api'
import { useAppStore } from '@/stores/app'
import SolarAddFolderLinear from '~icons/solar/add-folder-linear'
import SolarArrowRightUpLinear from '~icons/solar/arrow-right-up-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarFullScreenSquareLinear from '~icons/solar/full-screen-square-linear'
import SolarInboxInLinear from '~icons/solar/inbox-in-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'
import SolarMagniferZoomInLinear from '~icons/solar/magnifer-zoom-in-linear'
import SolarMagniferZoomOutLinear from '~icons/solar/magnifer-zoom-out-linear'
import SolarMapLinear from '~icons/solar/map-linear'
import SolarPenLinear from '~icons/solar/pen-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const props = defineProps<{
  spaceId: string
  spaceName: string
  items: Item[]
  sections: Section[]
  selectedItemId: string | null
}>()

const emit = defineEmits<{
  openItem: [id: string]
  refresh: []
  openAutoOrganize: []
}>()

const app = useAppStore()
const { activeCopiedRef, copyRef } = useCopyTag()

const viewportRef = ref<HTMLElement | null>(null)
const minimapRef = ref<HTMLElement | null>(null)
const viewportSize = reactive({ width: 0, height: 0 })
const camX = ref(0)
const camY = ref(0)
const zoom = ref(1)
const spaceHeld = ref(false)
const isPanning = ref(false)
let activePanPointerId: number | null = null
let activeDragCleanup: (() => void) | null = null
const canvasSearch = ref('')
const highlightedId = ref<string | null>(null)
const trayOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 768 : true)
const minimapOpen = ref(false)
const autoFramedSpaceId = ref<string | null>(null)
const draggingItemId = ref<string | null>(null)
const editingSectionId = ref<string | null>(null)
const sectionTitleDraft = ref('')
const sectionInputRefs = ref<HTMLInputElement[]>([])
const failedImages = reactive<Record<string, boolean>>({})

function toggleMinimap() {
  minimapOpen.value = !minimapOpen.value
  if (minimapOpen.value && viewportSize.width < 1024) {
    trayOpen.value = false
  }
}

function openTray() {
  trayOpen.value = true
  if (viewportSize.width < 1024) {
    minimapOpen.value = false
  }
}

useResizeObserver(viewportRef, (entries) => {
  const rect = entries[0]?.contentRect
  if (rect) {
    viewportSize.width = rect.width
    viewportSize.height = rect.height
  }
})

// Local mutable overlay positions during active drag (1:1 pointer tracking without API spam)
const itemPosOverrides = reactive<
  Record<string, { x: number; y: number; w: number; sectionId: string | null }>
>({})
const sectionPosOverrides = reactive<
  Record<string, { x: number; y: number; width: number; height: number }>
>({})

const placedItems = computed(() => props.items.filter((i) => i.canvas_placed))
const unplacedItems = computed(() => props.items.filter((i) => !i.canvas_placed))

const searchTerm = computed(() => canvasSearch.value.trim().toLowerCase())

function matchesSearch(it: Item): boolean {
  if (!searchTerm.value) return true
  const hay =
    `${it.title} ${it.user_note} ${it.user_note_en} ${it.domain} ${(it.tags ?? []).join(' ')}`.toLowerCase()
  return hay.includes(searchTerm.value)
}

const matchingPlaced = computed(() => placedItems.value.filter(matchesSearch))

function getItemRect(it: Item) {
  const ov = itemPosOverrides[it.id]
  if (ov) return ov
  return {
    x: it.canvas_x,
    y: it.canvas_y,
    w: it.canvas_w || 280,
    sectionId: it.section_id ?? null,
  }
}

function getSectionRect(sec: Section) {
  const ov = sectionPosOverrides[sec.id]
  if (ov) return ov
  return { x: sec.x, y: sec.y, width: sec.width, height: sec.height }
}

// Persist & restore camera per space
function loadCamera(spaceId: string) {
  try {
    const raw = localStorage.getItem(`sp-cam:${spaceId}`)
    if (raw) {
      const parsed = JSON.parse(raw) as { x: number; y: number; z: number }
      if (Number.isFinite(parsed.x) && Number.isFinite(parsed.y) && Number.isFinite(parsed.z)) {
        camX.value = parsed.x
        camY.value = parsed.y
        zoom.value = clampZoom(parsed.z)
        return
      }
    }
  } catch {
    // ignore
  }
  camX.value = 60
  camY.value = 96
  zoom.value = 1
}

let camSaveTimer: ReturnType<typeof setTimeout> | null = null
function scheduleSaveCamera() {
  if (camSaveTimer) clearTimeout(camSaveTimer)
  const sid = props.spaceId
  camSaveTimer = setTimeout(() => {
    try {
      localStorage.setItem(
        `sp-cam:${sid}`,
        JSON.stringify({
          x: Math.round(camX.value),
          y: Math.round(camY.value),
          z: Number(zoom.value.toFixed(3)),
        }),
      )
    } catch {
      // ignore
    }
  }, 250)
}

watch(
  () => props.spaceId,
  (sid) => {
    Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    autoFramedSpaceId.value = null
    loadCamera(sid)
  },
  { immediate: true },
)

// Always teleport/frame directly onto the space's content when opening a Canvas
watch(
  [
    () => props.spaceId,
    () => placedItems.value.length,
    () => props.sections.length,
    () => viewportSize.width,
  ],
  ([sid, placedCount, secCount, vw]) => {
    if (vw <= 0 || autoFramedSpaceId.value === sid) return
    if (placedCount === 0 && secCount === 0) return
    autoFramedSpaceId.value = sid
    nextTick(() => fitAll(false))
  },
  { immediate: true },
)

onBeforeUnmount(() => {
  if (camSaveTimer) clearTimeout(camSaveTimer)
  activeDragCleanup?.()
  activeDragCleanup = null
})

watch(
  () => props.items,
  () => {
    if (!activeDragCleanup) {
      Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    }
  },
)

watch(
  () => props.sections,
  () => {
    if (!activeDragCleanup) {
      Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    }
  },
)

function clampZoom(z: number) {
  return Math.min(Math.max(z, 0.2), 2.5)
}

// Zoom keeping screen point (clientX, clientY) anchored to the same canvas coordinate
function zoomAtScreenPoint(nextZoom: number, clientX: number, clientY: number) {
  const el = viewportRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  const sx = clientX - rect.left
  const sy = clientY - rect.top
  const clamped = clampZoom(nextZoom)
  const ratio = clamped / zoom.value
  camX.value = sx - (sx - camX.value) * ratio
  camY.value = sy - (sy - camY.value) * ratio
  zoom.value = clamped
  scheduleSaveCamera()
}

function zoomByCenter(factor: number) {
  const el = viewportRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  zoomAtScreenPoint(zoom.value * factor, rect.left + rect.width / 2, rect.top + rect.height / 2)
}

function fitAll(persist = true) {
  const el = viewportRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  if (rect.width <= 0 || rect.height <= 0) return
  let minX = Infinity
  let minY = Infinity
  let maxX = -Infinity
  let maxY = -Infinity

  for (const sec of props.sections) {
    const r = getSectionRect(sec)
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y - 36)
    maxX = Math.max(maxX, r.x + r.width)
    maxY = Math.max(maxY, r.y + r.height)
  }
  for (const it of placedItems.value) {
    const r = getItemRect(it)
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.w)
    maxY = Math.max(maxY, r.y + 260)
  }

  if (!Number.isFinite(minX)) {
    camX.value = rect.width < 640 ? 24 : 60
    camY.value = 96
    zoom.value = 1
    if (persist) scheduleSaveCamera()
    return
  }

  const padX = rect.width < 640 ? 24 : 88
  const padTop = 84
  const padBottom = 88
  const availW = Math.max(160, rect.width - padX * 2)
  const availH = Math.max(160, rect.height - padTop - padBottom)
  const contentW = Math.max(200, maxX - minX)
  const contentH = Math.max(200, maxY - minY)
  const nextZ = clampZoom(Math.min(availW / contentW, availH / contentH, 1.05))
  zoom.value = nextZ
  camX.value = padX + (availW - contentW * nextZ) / 2 - minX * nextZ
  camY.value = padTop + (availH - contentH * nextZ) / 2 - minY * nextZ
  if (persist) scheduleSaveCamera()
}

// --- Interactive Minimap geometry & tap/drag camera teleport ---
const MINIMAP_W = 196
const MINIMAP_H = 128

const minimapModel = computed(() => {
  const vw = viewportSize.width || 390
  const vh = viewportSize.height || 800
  const vpWorld = {
    x: -camX.value / zoom.value,
    y: -camY.value / zoom.value,
    w: vw / zoom.value,
    h: vh / zoom.value,
  }

  let minX = vpWorld.x
  let minY = vpWorld.y
  let maxX = vpWorld.x + vpWorld.w
  let maxY = vpWorld.y + vpWorld.h

  const secRects = props.sections.map((s) => {
    const r = getSectionRect(s)
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.width)
    maxY = Math.max(maxY, r.y + r.height)
    return { id: s.id, x: r.x, y: r.y, w: r.width, h: r.height }
  })

  const itemRects = placedItems.value.map((it) => {
    const r = getItemRect(it)
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.w)
    maxY = Math.max(maxY, r.y + 220)
    return { id: it.id, x: r.x, y: r.y, w: r.w, h: 220 }
  })

  const margin = 180
  minX -= margin
  minY -= margin
  maxX += margin
  maxY += margin

  const worldW = Math.max(400, maxX - minX)
  const worldH = Math.max(300, maxY - minY)
  const scale = Math.min((MINIMAP_W - 12) / worldW, (MINIMAP_H - 12) / worldH)
  const offX = (MINIMAP_W - worldW * scale) / 2
  const offY = (MINIMAP_H - worldH * scale) / 2

  const mapRect = (r: { x: number; y: number; w: number; h: number }) => ({
    x: offX + (r.x - minX) * scale,
    y: offY + (r.y - minY) * scale,
    w: Math.max(3, r.w * scale),
    h: Math.max(3, r.h * scale),
  })

  return {
    minX,
    minY,
    scale,
    offX,
    offY,
    sections: secRects.map((s) => ({ id: s.id, ...mapRect(s) })),
    items: itemRects.map((i) => ({ id: i.id, ...mapRect(i) })),
    viewport: mapRect(vpWorld),
  }
})

let minimapDragging = false
function panFromMinimapEvent(e: PointerEvent) {
  const el = minimapRef.value
  const vpEl = viewportRef.value
  if (!el || !vpEl) return
  const rect = el.getBoundingClientRect()
  const mx = e.clientX - rect.left
  const my = e.clientY - rect.top
  const m = minimapModel.value
  const worldX = m.minX + (mx - m.offX) / m.scale
  const worldY = m.minY + (my - m.offY) / m.scale
  const vpRect = vpEl.getBoundingClientRect()
  camX.value = vpRect.width / 2 - worldX * zoom.value
  camY.value = vpRect.height / 2 - worldY * zoom.value
  scheduleSaveCamera()
}

function onMinimapPointerDown(e: PointerEvent) {
  e.stopPropagation()
  minimapDragging = true
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  panFromMinimapEvent(e)
}

function onMinimapPointerMove(e: PointerEvent) {
  if (!minimapDragging) return
  panFromMinimapEvent(e)
}

function onMinimapPointerEnd(e: PointerEvent) {
  if (!minimapDragging) return
  minimapDragging = false
  try {
    ;(e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId)
  } catch {
    // ignore
  }
}

function focusItem(it: Item) {
  const el = viewportRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  const r = getItemRect(it)
  const targetZ = Math.max(zoom.value, 0.95)
  zoom.value = clampZoom(targetZ)
  camX.value = rect.width / 2 - (r.x + r.w / 2) * zoom.value
  camY.value = rect.height / 2 - (r.y + 120) * zoom.value
  highlightedId.value = it.id
  setTimeout(() => {
    if (highlightedId.value === it.id) highlightedId.value = null
  }, 1800)
  scheduleSaveCamera()
}

function focusFirstSearchMatch() {
  const first = matchingPlaced.value[0]
  if (first) focusItem(first)
}

// Wheel: Ctrl/Meta + wheel or pinch zooms; plain wheel/trackpad pans
function normalizeWheelDelta(delta: number, mode: number): number {
  if (mode === 1) return delta * 16 // DOM_DELTA_LINE (Firefox)
  if (mode === 2) return delta * 400 // DOM_DELTA_PAGE
  return delta
}

function onWheel(e: WheelEvent) {
  const dx = normalizeWheelDelta(e.deltaX, e.deltaMode)
  const dy = normalizeWheelDelta(e.deltaY, e.deltaMode)
  if (e.ctrlKey || e.metaKey) {
    e.preventDefault()
    const factor = Math.exp(-dy * 0.004)
    zoomAtScreenPoint(zoom.value * factor, e.clientX, e.clientY)
  } else {
    e.preventDefault()
    camX.value -= dx
    camY.value -= dy
    scheduleSaveCamera()
  }
}

// Panning (1-finger / bg / Space+drag / middle button) + native 2-finger pinch-to-zoom
let panStartX = 0
let panStartY = 0
let panOrigX = 0
let panOrigY = 0
const touchPoints = new Map<number, { x: number; y: number }>()
let pinchPrevDist = 0

function onViewportPointerDown(e: PointerEvent) {
  if (e.pointerType === 'touch') {
    touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (touchPoints.size === 2) {
      // Cancel any active single-finger card/section drag so pinch never corrupts positions
      if (activeDragCleanup) {
        activeDragCleanup()
        activeDragCleanup = null
        draggingItemId.value = null
        Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
        Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
      }
      isPanning.value = false
      activePanPointerId = null
      const pts = Array.from(touchPoints.values())
      pinchPrevDist = Math.hypot(pts[1]!.x - pts[0]!.x, pts[1]!.y - pts[0]!.y)
      return
    }
  }

  if (activePanPointerId !== null) return
  const target = e.target as HTMLElement
  const isBg = target === viewportRef.value || target.dataset.canvasBg === 'true'
  if (e.button === 1 || (e.button === 0 && (spaceHeld.value || isBg))) {
    e.preventDefault()
    activePanPointerId = e.pointerId
    isPanning.value = true
    panStartX = e.clientX
    panStartY = e.clientY
    panOrigX = camX.value
    panOrigY = camY.value
    viewportRef.value?.setPointerCapture(e.pointerId)
  }
}

function onViewportPointerMove(e: PointerEvent) {
  if (e.pointerType === 'touch' && touchPoints.has(e.pointerId)) {
    touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (touchPoints.size === 2) {
      const pts = Array.from(touchPoints.values())
      const dist = Math.hypot(pts[1]!.x - pts[0]!.x, pts[1]!.y - pts[0]!.y)
      if (pinchPrevDist > 10 && dist > 10) {
        const midX = (pts[0]!.x + pts[1]!.x) / 2
        const midY = (pts[0]!.y + pts[1]!.y) / 2
        zoomAtScreenPoint(zoom.value * (dist / pinchPrevDist), midX, midY)
      }
      pinchPrevDist = dist
      return
    }
  }

  if (!isPanning.value || e.pointerId !== activePanPointerId) return
  camX.value = panOrigX + (e.clientX - panStartX)
  camY.value = panOrigY + (e.clientY - panStartY)
}

function onViewportPointerEnd(e: PointerEvent) {
  if (e.pointerType === 'touch') {
    touchPoints.delete(e.pointerId)
    if (touchPoints.size < 2) {
      pinchPrevDist = 0
    }
  }
  if (!isPanning.value || e.pointerId !== activePanPointerId) return
  isPanning.value = false
  activePanPointerId = null
  try {
    viewportRef.value?.releasePointerCapture(e.pointerId)
  } catch {
    // ignore
  }
  scheduleSaveCamera()
}

// Space-to-pan (never armed while editing text or inside overlays; cleared on blur)
function isEditable(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  return el.tagName === 'INPUT' || el.tagName === 'TEXTAREA' || el.isContentEditable
}

useEventListener(window, 'keydown', (e: KeyboardEvent) => {
  if (e.code === 'Space' && !isEditable(e.target) && !app.hasOpenOverlay) {
    e.preventDefault()
    spaceHeld.value = true
  }
})
useEventListener(window, 'keyup', (e: KeyboardEvent) => {
  if (e.code === 'Space') spaceHeld.value = false
})
useEventListener(window, 'blur', () => {
  spaceHeld.value = false
  isPanning.value = false
  activePanPointerId = null
  activeDragCleanup?.()
  activeDragCleanup = null
})

// --- Card dragging (1:1 pointer tracking + section auto-assignment) ---
function findContainingSection(cx: number, cy: number): Section | null {
  for (let i = props.sections.length - 1; i >= 0; i--) {
    const sec = props.sections[i]
    if (!sec) continue
    const r = getSectionRect(sec)
    if (cx >= r.x && cx <= r.x + r.width && cy >= r.y && cy <= r.y + r.height) {
      return sec
    }
  }
  return null
}

function onCardPointerDown(e: PointerEvent, it: Item) {
  if (e.button !== 0 || spaceHeld.value || activeDragCleanup) return
  if ((e.target as HTMLElement).closest('button, a')) return

  const pointerId = e.pointerId
  const startX = e.clientX
  const startY = e.clientY
  const orig = getItemRect(it)
  let moved = false
  const targetEl = e.currentTarget as HTMLElement
  targetEl.setPointerCapture(pointerId)

  const cleanup = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    window.removeEventListener('pointercancel', onCancel)
    if (activeDragCleanup === cleanup) activeDragCleanup = null
    if (draggingItemId.value === it.id) draggingItemId.value = null
    try {
      targetEl.releasePointerCapture(pointerId)
    } catch {
      // ignore
    }
  }

  const deadzone = e.pointerType === 'touch' ? 8 : 5
  const onMove = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId || touchPoints.size >= 2) return
    const dx = ev.clientX - startX
    const dy = ev.clientY - startY
    if (!moved && Math.hypot(dx, dy) < deadzone) return
    moved = true
    draggingItemId.value = it.id
    itemPosOverrides[it.id] = {
      x: Math.round(orig.x + dx / zoom.value),
      y: Math.round(orig.y + dy / zoom.value),
      w: orig.w,
      sectionId: orig.sectionId,
    }
  }

  const onCancel = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()
    delete itemPosOverrides[it.id]
  }

  const onUp = async (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()

    if (!moved) {
      emit('openItem', it.id)
      return
    }

    const finalRect = itemPosOverrides[it.id]
    if (!finalRect) return
    const sec = findContainingSection(finalRect.x + finalRect.w / 2, finalRect.y + 80)
    finalRect.sectionId = sec?.id ?? null

    const { error } = await api.POST('/api/v1/canvas/batch', {
      body: {
        items: [
          {
            id: it.id,
            section_id: finalRect.sectionId ?? undefined,
            canvas_placed: true,
            canvas_x: finalRect.x,
            canvas_y: finalRect.y,
            canvas_w: finalRect.w,
          },
        ],
      },
    })
    if (error) {
      delete itemPosOverrides[it.id]
      toast.error('Failed to save card position')
      return
    }
    emit('refresh')
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

// --- Section drag (moves section + all contained cards together!) ---
function onSectionDragStart(e: PointerEvent, sec: Section) {
  if (e.button !== 0 || spaceHeld.value || activeDragCleanup) return
  if ((e.target as HTMLElement).closest('button, input')) return

  const pointerId = e.pointerId
  const startX = e.clientX
  const startY = e.clientY
  const origSec = getSectionRect(sec)
  const childItems = placedItems.value.filter((it) => {
    const r = getItemRect(it)
    if (r.sectionId === sec.id) return true
    const cx = r.x + r.w / 2
    const cy = r.y + 60
    return (
      cx >= origSec.x &&
      cx <= origSec.x + origSec.width &&
      cy >= origSec.y &&
      cy <= origSec.y + origSec.height
    )
  })
  const origChildren = childItems.map((it) => ({ id: it.id, rect: { ...getItemRect(it) } }))

  let moved = false
  const cleanup = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    window.removeEventListener('pointercancel', onCancel)
    if (activeDragCleanup === cleanup) activeDragCleanup = null
  }

  const rollback = () => {
    delete sectionPosOverrides[sec.id]
    for (const c of origChildren) delete itemPosOverrides[c.id]
  }

  const onMove = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    const dx = (ev.clientX - startX) / zoom.value
    const dy = (ev.clientY - startY) / zoom.value
    if (!moved && Math.hypot(ev.clientX - startX, ev.clientY - startY) < 4) return
    moved = true
    sectionPosOverrides[sec.id] = {
      x: Math.round(origSec.x + dx),
      y: Math.round(origSec.y + dy),
      width: origSec.width,
      height: origSec.height,
    }
    for (const c of origChildren) {
      itemPosOverrides[c.id] = {
        x: Math.round(c.rect.x + dx),
        y: Math.round(c.rect.y + dy),
        w: c.rect.w,
        sectionId: sec.id,
      }
    }
  }

  const onCancel = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()
    rollback()
  }

  const onUp = async (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()
    if (!moved) return
    const finalSec = sectionPosOverrides[sec.id]
    if (!finalSec) return

    const { error } = await api.POST('/api/v1/canvas/batch', {
      body: {
        sections: [
          {
            id: sec.id,
            x: finalSec.x,
            y: finalSec.y,
            width: finalSec.width,
            height: finalSec.height,
          },
        ],
        items: origChildren.map((c) => {
          const r = itemPosOverrides[c.id] ?? c.rect
          return {
            id: c.id,
            section_id: sec.id,
            canvas_placed: true,
            canvas_x: r.x,
            canvas_y: r.y,
            canvas_w: r.w,
          }
        }),
      },
    })
    if (error) {
      rollback()
      toast.error('Failed to save section position')
      return
    }
    emit('refresh')
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

// --- Section resize handle ---
function onSectionResizeStart(e: PointerEvent, sec: Section) {
  if (e.button !== 0 || activeDragCleanup) return
  e.stopPropagation()
  const pointerId = e.pointerId
  const startX = e.clientX
  const startY = e.clientY
  const orig = getSectionRect(sec)
  const targetEl = e.currentTarget as HTMLElement
  targetEl.setPointerCapture(pointerId)

  const cleanup = () => {
    window.removeEventListener('pointermove', onMove)
    window.removeEventListener('pointerup', onUp)
    window.removeEventListener('pointercancel', onCancel)
    if (activeDragCleanup === cleanup) activeDragCleanup = null
    try {
      targetEl.releasePointerCapture(pointerId)
    } catch {
      // ignore
    }
  }

  const onMove = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    const dx = (ev.clientX - startX) / zoom.value
    const dy = (ev.clientY - startY) / zoom.value
    sectionPosOverrides[sec.id] = {
      x: orig.x,
      y: orig.y,
      width: Math.max(280, Math.round(orig.width + dx)),
      height: Math.max(200, Math.round(orig.height + dy)),
    }
  }

  const onCancel = (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()
    delete sectionPosOverrides[sec.id]
  }

  const onUp = async (ev: PointerEvent) => {
    if (ev.pointerId !== pointerId) return
    cleanup()
    const finalSec = sectionPosOverrides[sec.id]
    if (!finalSec) return
    const { error } = await api.PATCH('/api/v1/sections/{id}', {
      params: { path: { id: sec.id } },
      body: { width: finalSec.width, height: finalSec.height },
    })
    if (error) {
      delete sectionPosOverrides[sec.id]
      toast.error('Failed to resize section')
      return
    }
    emit('refresh')
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

// --- Section CRUD ---
async function createSectionAtCenter() {
  const el = viewportRef.value
  const cx = el ? (el.clientWidth / 2 - camX.value) / zoom.value - 300 : 100
  const cy = el ? (el.clientHeight / 2 - camY.value) / zoom.value - 200 : 120
  const { data, error } = await api.POST('/api/v1/spaces/{space_id}/sections', {
    params: { path: { space_id: props.spaceId } },
    body: {
      title: `Section ${props.sections.length + 1}`,
      x: Math.round(cx),
      y: Math.round(cy),
      width: 640,
      height: 420,
      color: 'neutral',
    },
  })
  if (error || !data) {
    toast.error('Failed to create section')
    return
  }
  emit('refresh')
  editingSectionId.value = data.section.id
  sectionTitleDraft.value = data.section.title
}

function startRenameSection(sec: Section) {
  editingSectionId.value = sec.id
  sectionTitleDraft.value = sec.title
  nextTick(() => {
    sectionInputRefs.value[0]?.focus()
    sectionInputRefs.value[0]?.select()
  })
}

async function commitRenameSection(sec: Section) {
  const next = sectionTitleDraft.value.trim()
  editingSectionId.value = null
  if (!next || next === sec.title) return
  const { error } = await api.PATCH('/api/v1/sections/{id}', {
    params: { path: { id: sec.id } },
    body: { title: next },
  })
  if (error) {
    toast.error('Failed to rename section')
    return
  }
  emit('refresh')
}

async function deleteSection(sec: Section) {
  const snapshot = { ...sec }
  const { error } = await api.DELETE('/api/v1/sections/{id}', { params: { path: { id: sec.id } } })
  if (error) {
    toast.error('Failed to remove section')
    return
  }
  emit('refresh')
  toast.success(`Removed section "${snapshot.title}"`, {
    duration: 6000,
    action: {
      label: 'Undo',
      onClick: async () => {
        const { error: restoreErr } = await api.POST('/api/v1/spaces/{space_id}/sections', {
          params: { path: { space_id: props.spaceId } },
          body: {
            title: snapshot.title,
            x: snapshot.x,
            y: snapshot.y,
            width: snapshot.width,
            height: snapshot.height,
            color: snapshot.color,
          },
        })
        if (restoreErr) {
          toast.error('Could not restore section')
          return
        }
        emit('refresh')
        toast.success(`Restored "${snapshot.title}"`)
      },
    },
  })
}

// Place single unplaced item into current viewport center
async function placeUnplacedItem(it: Item, idxOffset = 0) {
  const el = viewportRef.value
  const cx = el ? (el.clientWidth / 2 - camX.value) / zoom.value - 140 : 120
  const cy = el ? (el.clientHeight / 2 - camY.value) / zoom.value - 120 : 140
  const x = Math.round(cx + (idxOffset % 3) * 300)
  const y = Math.round(cy + Math.floor(idxOffset / 3) * 260)
  const { error } = await api.POST('/api/v1/canvas/batch', {
    body: {
      items: [{ id: it.id, canvas_placed: true, canvas_x: x, canvas_y: y, canvas_w: 280 }],
    },
  })
  if (error) {
    toast.error('Failed to place item on canvas')
    return
  }
  emit('refresh')
}

async function placeAllUnplaced() {
  if (unplacedItems.value.length === 0) return
  const el = viewportRef.value
  const baseX = el ? (el.clientWidth / 2 - camX.value) / zoom.value - 420 : 80
  const baseY = el ? (el.clientHeight / 2 - camY.value) / zoom.value - 200 : 120
  const moves = unplacedItems.value.map((it, idx) => ({
    id: it.id,
    canvas_placed: true,
    canvas_x: Math.round(baseX + (idx % 3) * 304),
    canvas_y: Math.round(baseY + Math.floor(idx / 3) * 280),
    canvas_w: 280,
  }))
  const { error } = await api.POST('/api/v1/canvas/batch', { body: { items: moves } })
  if (error) {
    toast.error('Failed to place items on canvas')
    return
  }
  emit('refresh')
  toast.success(`Placed ${moves.length} item(s) on canvas`)
}

const sectionColorClasses: Record<string, string> = {
  neutral: 'bg-[var(--bg-subtle)]',
  blue: 'bg-sky-500/[0.06]',
  emerald: 'bg-emerald-500/[0.06]',
  amber: 'bg-amber-500/[0.07]',
  violet: 'bg-violet-500/[0.06]',
}

function openExternal(url?: string) {
  if (url) window.open(url, '_blank', 'noopener,noreferrer')
}
</script>

<template>
  <div
    ref="viewportRef"
    data-canvas-bg="true"
    class="relative h-dvh w-full touch-none overflow-hidden overscroll-none select-none"
    :class="isPanning ? 'cursor-grabbing' : spaceHeld ? 'cursor-grab' : 'cursor-default'"
    :style="{
      '--inv-zoom': String(1 / zoom),
      backgroundImage: `radial-gradient(circle, var(--border-strong) 1px, transparent 1px)`,
      backgroundSize: `${24 * zoom}px ${24 * zoom}px`,
      backgroundPosition: `${camX}px ${camY}px`,
    }"
    @wheel="onWheel"
    @pointerdown="onViewportPointerDown"
    @pointermove="onViewportPointerMove"
    @pointerup="onViewportPointerEnd"
    @pointercancel="onViewportPointerEnd"
  >
    <!-- Transformed Infinite World Layer -->
    <div
      data-canvas-bg="true"
      class="absolute top-0 left-0 origin-top-left will-change-transform"
      :style="{ transform: `translate3d(${camX}px, ${camY}px, 0) scale(${zoom})` }"
    >
      <!-- Section Frames -->
      <div
        v-for="sec in sections"
        :key="sec.id"
        class="group/sec absolute rounded-2xl"
        :class="sectionColorClasses[sec.color] ?? sectionColorClasses.neutral"
        :style="{
          left: `${getSectionRect(sec).x}px`,
          top: `${getSectionRect(sec).y}px`,
          width: `${getSectionRect(sec).width}px`,
          height: `${getSectionRect(sec).height}px`,
          boxShadow: `0 0 0 calc(1px * var(--inv-zoom, 1)) var(--border-strong)`,
        }"
      >
        <!-- Section Header (drag handle + inline rename + copy sec tag) -->
        <div
          class="flex h-10 cursor-grab items-center justify-between gap-2 px-3 active:cursor-grabbing"
          @pointerdown="onSectionDragStart($event, sec)"
        >
          <div class="flex min-w-0 items-center gap-2">
            <input
              v-if="editingSectionId === sec.id"
              ref="sectionInputRefs"
              v-model="sectionTitleDraft"
              type="text"
              aria-label="Section title"
              class="h-7 rounded-md bg-[var(--bg-surface)] px-2 text-[13px] font-semibold text-[var(--fg-primary)]"
              @keydown.enter="commitRenameSection(sec)"
              @keydown.esc.stop="editingSectionId = null"
              @blur="commitRenameSection(sec)"
            />
            <span
              v-else
              class="cursor-text truncate text-[13px] font-semibold text-[var(--fg-primary)]"
              title="Double-click to rename section"
              @dblclick.stop="startRenameSection(sec)"
            >
              {{ sec.title }}
            </span>
          </div>

          <div
            class="sp-sec-actions flex items-center gap-0.5 opacity-0 transition-opacity duration-150 group-hover/sec:opacity-100 focus-within:opacity-100"
          >
            <IconButton label="Rename section" size="sm" @click="startRenameSection(sec)">
              <SolarPenLinear aria-hidden="true" class="size-4" />
            </IconButton>

            <IconButton
              :label="activeCopiedRef === sec.ref_tag ? 'Copied' : `Copy ${sec.ref_tag}`"
              size="sm"
              @click="copyRef(sec.ref_tag)"
            >
              <SolarCheckCircleBoldDuotone
                v-if="activeCopiedRef === sec.ref_tag"
                aria-hidden="true"
                class="size-4 text-[var(--focus-ring)]"
              />
              <SolarCopyLinear v-else aria-hidden="true" class="size-4" />
            </IconButton>

            <IconButton label="Delete section" size="sm" danger @click="deleteSection(sec)">
              <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
            </IconButton>
          </div>
        </div>

        <!-- Bottom-right resize grip (zoom-compensated hit target) -->
        <div
          role="presentation"
          class="sp-sec-actions absolute right-0 bottom-0 cursor-nwse-resize rounded-br-2xl opacity-0 transition-opacity group-hover/sec:opacity-100"
          :style="{
            width: 'calc(24px * var(--inv-zoom, 1))',
            height: 'calc(24px * var(--inv-zoom, 1))',
          }"
          @pointerdown="onSectionResizeStart($event, sec)"
        >
          <div
            class="absolute right-1.5 bottom-1.5 size-2 rounded-br border-r-2 border-b-2 border-[var(--fg-muted)]"
          />
        </div>
      </div>

      <!-- Placed Canvas Cards (keyboard accessible via Tab + Enter/Space) -->
      <article
        v-for="it in placedItems"
        :key="it.id"
        tabindex="0"
        :aria-label="it.title || it.domain || 'Saved reference'"
        class="sp-card sp-card-surface sp-squircle group absolute touch-none overflow-hidden rounded-2xl"
        :class="[
          draggingItemId === it.id && 'z-20 shadow-[var(--shadow-overlay)]',
          (selectedItemId === it.id || highlightedId === it.id) &&
            'ring-2 ring-[var(--focus-ring)]',
          searchTerm && !matchesSearch(it) && 'opacity-20',
        ]"
        :style="{
          left: `${getItemRect(it).x}px`,
          top: `${getItemRect(it).y}px`,
          width: `${getItemRect(it).w}px`,
        }"
        @pointerdown="onCardPointerDown($event, it)"
        @keydown.enter.self="emit('openItem', it.id)"
        @keydown.space.self.prevent="emit('openItem', it.id)"
      >
        <div
          v-if="(it.thumb_url || it.media_url) && !failedImages[it.id]"
          class="w-full overflow-hidden bg-[var(--bg-subtle)]"
        >
          <img
            :src="resolveMediaUrl(it.thumb_url || it.media_url)"
            :alt="it.title || 'Saved preview'"
            draggable="false"
            class="block h-auto max-h-[380px] w-full object-cover object-top"
            @error="failedImages[it.id] = true"
          />
        </div>
        <div
          v-else
          class="flex h-24 w-full items-center justify-center bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
        >
          <KindIcon :name="it.kind" size="size-6 opacity-55" />
        </div>

        <div class="space-y-1 p-3">
          <h3 class="line-clamp-2 text-[13.5px] font-medium leading-snug text-[var(--fg-primary)]">
            {{ it.title || it.domain }}
          </h3>
          <div class="flex items-center gap-1.5 text-[11.5px] text-[var(--fg-muted)]">
            <KindIcon :name="it.kind" size="size-3.5 shrink-0" />
            <span class="truncate">{{ it.domain || it.kind }}</span>
          </div>
        </div>

        <div
          class="sp-card-actions absolute top-2 right-2 z-10 flex items-center gap-1 rounded-xl bg-[var(--bg-surface)]/92 p-1 backdrop-blur-md shadow-[var(--shadow-pill)]"
        >
          <IconButton
            :label="activeCopiedRef === it.ref_tag ? 'Copied' : `Copy ${it.ref_tag}`"
            size="sm"
            class="rounded-lg"
            @click="copyRef(it.ref_tag)"
          >
            <SolarCheckCircleBoldDuotone
              v-if="activeCopiedRef === it.ref_tag"
              aria-hidden="true"
              class="size-4 text-[var(--focus-ring)]"
            />
            <SolarCopyLinear v-else aria-hidden="true" class="size-4" />
          </IconButton>
          <IconButton
            v-if="it.url"
            label="Open link"
            size="sm"
            class="sp-active-pill rounded-lg"
            @click="openExternal(it.url)"
          >
            <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
          </IconButton>
        </div>
      </article>
    </div>

    <!-- Empty Canvas Hint -->
    <div
      v-if="placedItems.length === 0 && sections.length === 0"
      class="pointer-events-none fixed top-1/2 left-1/2 -translate-x-1/2 -translate-y-1/2 text-center"
    >
      <p class="text-[14px] font-medium text-[var(--fg-secondary)]">
        {{ spaceName }} canvas is clear
      </p>
      <p class="mt-1 text-[12.5px] text-[var(--fg-muted)]">
        Place items from the Unplaced tray, create a Section, or run AI Auto-organize.
      </p>
    </div>

    <!-- Desktop Bottom-Left Zoom Pill (hidden on mobile where pinch + minimap handle navigation) -->
    <div
      class="sp-pill fixed bottom-4 left-6 z-[var(--z-chrome)] hidden h-10 items-center gap-0.5 rounded-full px-1.5 md:flex"
    >
      <IconButton label="Zoom out" size="sm" class="rounded-full" @click="zoomByCenter(0.8)">
        <SolarMagniferZoomOutLinear aria-hidden="true" class="size-4" />
      </IconButton>
      <span
        class="min-w-[44px] text-center font-mono text-[12px] text-[var(--fg-secondary)] tabular-nums"
      >
        {{ Math.round(zoom * 100) }}%
      </span>
      <IconButton label="Zoom in" size="sm" class="rounded-full" @click="zoomByCenter(1.25)">
        <SolarMagniferZoomInLinear aria-hidden="true" class="size-4" />
      </IconButton>
      <IconButton label="Fit all" size="sm" class="rounded-full" @click="fitAll()">
        <SolarFullScreenSquareLinear aria-hidden="true" class="size-4" />
      </IconButton>
    </div>

    <!-- Collapsible Floating Interactive Minimap (tap/drag to navigate + quick Fit/Zoom) -->
    <div
      v-if="minimapOpen"
      class="sp-overlay sp-pop-content fixed right-3 bottom-[calc(max(14px,env(safe-area-inset-bottom))+56px)] z-[var(--z-chrome)] overflow-hidden rounded-2xl p-2 md:right-6 md:bottom-[70px]"
      @pointerdown.stop
    >
      <div class="mb-1.5 flex items-center justify-between gap-2 px-1">
        <span class="text-[11px] font-medium text-[var(--fg-muted)]">Minimap</span>
        <div class="flex items-center gap-0.5">
          <IconButton
            label="Zoom out"
            size="sm"
            class="size-7 rounded-lg"
            @click="zoomByCenter(0.8)"
          >
            <SolarMagniferZoomOutLinear aria-hidden="true" class="size-3.5" />
          </IconButton>
          <IconButton
            label="Zoom in"
            size="sm"
            class="size-7 rounded-lg"
            @click="zoomByCenter(1.25)"
          >
            <SolarMagniferZoomInLinear aria-hidden="true" class="size-3.5" />
          </IconButton>
          <IconButton label="Fit all" size="sm" class="size-7 rounded-lg" @click="fitAll()">
            <SolarFullScreenSquareLinear aria-hidden="true" class="size-3.5" />
          </IconButton>
        </div>
      </div>

      <div
        ref="minimapRef"
        role="application"
        aria-label="Canvas minimap — tap or drag to pan"
        class="relative cursor-crosshair touch-none overflow-hidden rounded-xl bg-[var(--bg-subtle)]"
        :style="{ width: `${MINIMAP_W}px`, height: `${MINIMAP_H}px` }"
        @pointerdown="onMinimapPointerDown"
        @pointermove="onMinimapPointerMove"
        @pointerup="onMinimapPointerEnd"
        @pointercancel="onMinimapPointerEnd"
      >
        <!-- Sections -->
        <div
          v-for="s in minimapModel.sections"
          :key="`mm-sec-${s.id}`"
          class="pointer-events-none absolute rounded-[3px] border border-[var(--border-strong)] bg-[var(--bg-hover)]"
          :style="{
            left: `${s.x}px`,
            top: `${s.y}px`,
            width: `${s.w}px`,
            height: `${s.h}px`,
          }"
        />
        <!-- Placed items -->
        <div
          v-for="it in minimapModel.items"
          :key="`mm-it-${it.id}`"
          class="pointer-events-none absolute rounded-[2px] bg-[var(--fg-secondary)]/75"
          :style="{
            left: `${it.x}px`,
            top: `${it.y}px`,
            width: `${it.w}px`,
            height: `${it.h}px`,
          }"
        />
        <!-- Live viewport indicator -->
        <div
          class="pointer-events-none absolute rounded-[3px] border border-[var(--focus-ring)] bg-[var(--accent-tint)]"
          :style="{
            left: `${minimapModel.viewport.x}px`,
            top: `${minimapModel.viewport.y}px`,
            width: `${minimapModel.viewport.w}px`,
            height: `${minimapModel.viewport.h}px`,
          }"
        />
      </div>
    </div>

    <!-- Bottom Controls: Unified non-overlapping row on mobile; Center dock + Right minimap button on desktop -->
    <div
      class="pointer-events-none fixed inset-x-3 bottom-[max(14px,env(safe-area-inset-bottom))] z-[var(--z-chrome)] flex items-center gap-2 md:contents"
    >
      <!-- Canvas Action & Search Dock -->
      <div
        class="sp-pill pointer-events-auto flex h-11 min-w-0 flex-1 items-center gap-1.5 rounded-full px-2 md:fixed md:bottom-4 md:left-1/2 md:z-[var(--z-chrome)] md:w-auto md:flex-none md:-translate-x-1/2"
      >
        <IconButton
          label="New section frame"
          size="sm"
          class="shrink-0 rounded-full"
          @click="createSectionAtCenter"
        >
          <SolarAddFolderLinear aria-hidden="true" class="size-[18px]" />
        </IconButton>

        <div class="relative min-w-0 flex-1 md:w-52 md:flex-none">
          <label for="canvas-search-input" class="sr-only">Find on canvas</label>
          <SolarMagniferLinear
            aria-hidden="true"
            class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-[var(--fg-muted)]"
          />
          <input
            id="canvas-search-input"
            v-model="canvasSearch"
            type="search"
            placeholder="Find on canvas…"
            class="sp-field h-8 w-full rounded-full pr-7 pl-8 text-[12.5px] placeholder:text-[var(--fg-muted)]"
            @keydown.enter="focusFirstSearchMatch"
          />
          <button
            v-if="canvasSearch"
            type="button"
            aria-label="Clear canvas search"
            class="absolute top-1/2 right-1.5 flex size-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full text-[var(--fg-muted)] hover:text-[var(--fg-primary)]"
            @click="canvasSearch = ''"
          >
            <SolarCloseCircleLinear aria-hidden="true" class="size-3.5" />
          </button>
        </div>

        <IconButton
          label="AI Auto-organize canvas"
          size="sm"
          class="shrink-0 rounded-full"
          @click="emit('openAutoOrganize')"
        >
          <SolarStarsMinimalisticLinear aria-hidden="true" class="size-[18px]" />
        </IconButton>
      </div>

      <!-- Minimap Toggle Pill (right side on both mobile & desktop) -->
      <div
        class="sp-pill pointer-events-auto flex h-11 shrink-0 items-center rounded-full px-1 md:fixed md:right-6 md:bottom-4 md:z-[var(--z-chrome)]"
      >
        <IconButton
          :label="minimapOpen ? 'Hide minimap' : 'Show minimap'"
          :active="minimapOpen"
          class="rounded-full"
          @click="toggleMinimap"
        >
          <SolarMapLinear aria-hidden="true" class="size-[19px]" />
        </IconButton>
      </div>
    </div>

    <!-- Collapsible Floating Unplaced Tray (right side) -->
    <aside
      v-if="unplacedItems.length > 0"
      aria-label="Unplaced references"
      class="fixed top-20 right-4 z-[var(--z-chrome)] sm:right-6"
    >
      <div v-if="!trayOpen" class="sp-pill rounded-full p-1">
        <button
          type="button"
          class="pressable flex h-8 cursor-pointer items-center gap-2 rounded-full px-3 text-[12.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
          @click="openTray"
        >
          <SolarInboxInLinear aria-hidden="true" class="size-4" />
          <span>Unplaced</span>
          <span class="font-mono text-[11.5px] text-[var(--fg-muted)] tabular-nums">
            {{ unplacedItems.length }}
          </span>
        </button>
      </div>

      <div
        v-else
        class="sp-overlay flex max-h-[calc(100dvh-160px)] w-[min(18rem,calc(100vw-24px))] flex-col overflow-hidden rounded-2xl"
      >
        <div
          class="flex items-center justify-between gap-2 border-b border-[var(--border-hair)] px-3.5 py-2.5"
        >
          <div class="flex items-center gap-2 text-[13px] font-medium">
            <SolarInboxInLinear aria-hidden="true" class="size-4 text-[var(--fg-secondary)]" />
            <span>Unplaced</span>
            <span class="font-mono text-[11.5px] text-[var(--fg-muted)] tabular-nums">
              {{ unplacedItems.length }}
            </span>
          </div>

          <div class="flex items-center gap-1">
            <button
              type="button"
              class="pressable h-7 cursor-pointer rounded-lg bg-[var(--bg-subtle)] px-2 text-[11.5px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
              @click="placeAllUnplaced"
            >
              Place all
            </button>
            <IconButton label="Collapse tray" size="sm" @click="trayOpen = false">
              <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
            </IconButton>
          </div>
        </div>

        <div class="flex-1 space-y-1.5 overflow-y-auto overscroll-contain p-2">
          <button
            v-for="(it, idx) in unplacedItems"
            :key="it.id"
            type="button"
            class="pressable flex w-full cursor-pointer items-center gap-2.5 rounded-xl bg-[var(--bg-subtle)] p-2 text-left hover:bg-[var(--bg-hover)]"
            @click="placeUnplacedItem(it, idx)"
          >
            <img
              v-if="it.thumb_url"
              :src="resolveMediaUrl(it.thumb_url)"
              alt=""
              class="size-10 shrink-0 rounded-lg object-cover"
            />
            <div
              v-else
              class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-[var(--bg-surface)] text-[var(--fg-muted)]"
            >
              <KindIcon :name="it.kind" size="size-4" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="truncate text-[12.5px] font-medium text-[var(--fg-primary)]">
                {{ it.title || it.domain }}
              </div>
              <div class="truncate text-[11px] text-[var(--fg-muted)]">Click to place on board</div>
            </div>
          </button>
        </div>
      </div>
    </aside>
  </div>
</template>
