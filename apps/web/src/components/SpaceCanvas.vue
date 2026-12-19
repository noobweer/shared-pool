<script setup lang="ts">
import type { Item, Section } from '@shared-pool/api-client'
import { useEventListener, useResizeObserver } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import CanvasItemCard from '@/components/canvas/CanvasItemCard.vue'
import CanvasMinimap from '@/components/canvas/CanvasMinimap.vue'
import CanvasSectionNode from '@/components/canvas/CanvasSectionNode.vue'
import CanvasToolbar from '@/components/canvas/CanvasToolbar.vue'
import CanvasUnplacedTray from '@/components/canvas/CanvasUnplacedTray.vue'
import {
  clampZoom,
  computeFitCamera,
  findContainingSection,
  type ItemRect,
  itemMatchesSearch,
  loadSavedCamera,
  normalizeWheelDelta,
  saveCamera,
  type SectionRect,
} from '@/components/canvas/canvasMath'
import { useCopyTag } from '@/composables/useCopyTag'
import { api } from '@/lib/api'
import { useAppStore } from '@/stores/app'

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
const itemPosOverrides = reactive<Record<string, ItemRect>>({})
const sectionPosOverrides = reactive<Record<string, SectionRect>>({})

const placedItems = computed(() => props.items.filter((i) => i.canvas_placed))
const unplacedItems = computed(() => props.items.filter((i) => !i.canvas_placed))
const searchTerm = computed(() => canvasSearch.value.trim().toLowerCase())
const matchingPlaced = computed(() =>
  placedItems.value.filter((it) => itemMatchesSearch(it, searchTerm.value)),
)

function getItemRect(it: Item): ItemRect {
  return (
    itemPosOverrides[it.id] ?? {
      x: it.canvas_x,
      y: it.canvas_y,
      w: it.canvas_w || 280,
      sectionId: it.section_id ?? null,
    }
  )
}

function getSectionRect(sec: Section): SectionRect {
  return sectionPosOverrides[sec.id] ?? { x: sec.x, y: sec.y, width: sec.width, height: sec.height }
}

const minimapSectionRects = computed(() =>
  props.sections.map((s) => {
    const r = getSectionRect(s)
    return { id: s.id, x: r.x, y: r.y, w: r.width, h: r.height }
  }),
)

const minimapItemRects = computed(() =>
  placedItems.value.map((it) => {
    const r = getItemRect(it)
    return { id: it.id, x: r.x, y: r.y, w: r.w, h: 220 }
  }),
)

let camSaveTimer: ReturnType<typeof setTimeout> | null = null
function scheduleSaveCamera() {
  if (camSaveTimer) clearTimeout(camSaveTimer)
  const sid = props.spaceId
  camSaveTimer = setTimeout(() => {
    saveCamera(sid, camX.value, camY.value, zoom.value)
  }, 250)
}

watch(
  () => props.spaceId,
  (sid) => {
    Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    autoFramedSpaceId.value = null
    const saved = loadSavedCamera(sid)
    camX.value = saved.x
    camY.value = saved.y
    zoom.value = saved.z
  },
  { immediate: true },
)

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

let inFlightSaves = 0

watch(
  () => props.items,
  () => {
    if (!activeDragCleanup && inFlightSaves === 0) {
      Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    }
  },
)

watch(
  () => props.sections,
  () => {
    if (!activeDragCleanup && inFlightSaves === 0) {
      Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    }
  },
)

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
  const next = computeFitCamera(
    rect.width,
    rect.height,
    props.sections.map(getSectionRect),
    placedItems.value.map(getItemRect),
  )
  zoom.value = next.z
  camX.value = next.x
  camY.value = next.y
  if (persist) scheduleSaveCamera()
}

function panToWorldPoint(worldX: number, worldY: number) {
  const el = viewportRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  camX.value = rect.width / 2 - worldX * zoom.value
  camY.value = rect.height / 2 - worldY * zoom.value
  scheduleSaveCamera()
}

function focusItem(it: Item) {
  const r = getItemRect(it)
  zoom.value = clampZoom(Math.max(zoom.value, 0.95))
  panToWorldPoint(r.x + r.w / 2, r.y + 120)
  highlightedId.value = it.id
  setTimeout(() => {
    if (highlightedId.value === it.id) highlightedId.value = null
  }, 1800)
}

function focusFirstSearchMatch() {
  const first = matchingPlaced.value[0]
  if (first) focusItem(first)
}

function onWheel(e: WheelEvent) {
  const dx = normalizeWheelDelta(e.deltaX, e.deltaMode)
  const dy = normalizeWheelDelta(e.deltaY, e.deltaMode)
  e.preventDefault()
  if (e.ctrlKey || e.metaKey) {
    zoomAtScreenPoint(zoom.value * Math.exp(-dy * 0.004), e.clientX, e.clientY)
  } else {
    camX.value -= dx
    camY.value -= dy
    scheduleSaveCamera()
  }
}

// Panning (bg / Space+drag / middle button) + native 2-finger pinch-to-zoom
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
        zoomAtScreenPoint(
          zoom.value * (dist / pinchPrevDist),
          (pts[0]!.x + pts[1]!.x) / 2,
          (pts[0]!.y + pts[1]!.y) / 2,
        )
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
    if (touchPoints.size < 2) pinchPrevDist = 0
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
  if (activeDragCleanup) {
    activeDragCleanup()
    activeDragCleanup = null
    if (inFlightSaves === 0) {
      Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
      Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    }
  }
})

// --- Card dragging ---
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
    const sec = findContainingSection(
      props.sections,
      getSectionRect,
      finalRect.x + finalRect.w / 2,
      finalRect.y + 80,
    )
    finalRect.sectionId = sec?.id ?? null

    inFlightSaves++
    try {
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
    } finally {
      inFlightSaves--
    }
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

// --- Section drag (moves section + contained cards together) ---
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

    inFlightSaves++
    try {
      const { error } = await api.POST('/api/v1/canvas/batch', {
        body: {
          sections: [{ id: sec.id, ...finalSec }],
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
    } finally {
      inFlightSaves--
    }
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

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
    sectionPosOverrides[sec.id] = {
      x: orig.x,
      y: orig.y,
      width: Math.max(280, Math.round(orig.width + (ev.clientX - startX) / zoom.value)),
      height: Math.max(200, Math.round(orig.height + (ev.clientY - startY) / zoom.value)),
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
    inFlightSaves++
    try {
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
    } finally {
      inFlightSaves--
    }
  }

  activeDragCleanup = cleanup
  window.addEventListener('pointermove', onMove)
  window.addEventListener('pointerup', onUp)
  window.addEventListener('pointercancel', onCancel)
}

// --- Section CRUD & unplaced placement ---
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

async function placeUnplacedItem(it: Item, idxOffset = 0) {
  const el = viewportRef.value
  const cx = el ? (el.clientWidth / 2 - camX.value) / zoom.value - 140 : 120
  const cy = el ? (el.clientHeight / 2 - camY.value) / zoom.value - 120 : 140
  const { error } = await api.POST('/api/v1/canvas/batch', {
    body: {
      items: [
        {
          id: it.id,
          canvas_placed: true,
          canvas_x: Math.round(cx + (idxOffset % 3) * 300),
          canvas_y: Math.round(cy + Math.floor(idxOffset / 3) * 260),
          canvas_w: 280,
        },
      ],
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
      <CanvasSectionNode
        v-for="sec in sections"
        :key="sec.id"
        v-model:title-draft="sectionTitleDraft"
        :section="sec"
        :rect="getSectionRect(sec)"
        :editing="editingSectionId === sec.id"
        :copied="activeCopiedRef === sec.ref_tag"
        @drag-start="onSectionDragStart($event, sec)"
        @resize-start="onSectionResizeStart($event, sec)"
        @start-rename="startRenameSection(sec)"
        @commit-rename="commitRenameSection(sec)"
        @cancel-rename="editingSectionId = null"
        @copy-ref="copyRef(sec.ref_tag)"
        @delete="deleteSection(sec)"
      />

      <CanvasItemCard
        v-for="it in placedItems"
        :key="it.id"
        :item="it"
        :rect="getItemRect(it)"
        :dragging="draggingItemId === it.id"
        :selected="selectedItemId === it.id || highlightedId === it.id"
        :dimmed="Boolean(searchTerm && !itemMatchesSearch(it, searchTerm))"
        :copied="activeCopiedRef === it.ref_tag"
        @pointer-down="onCardPointerDown($event, it)"
        @open="emit('openItem', it.id)"
        @copy-ref="copyRef(it.ref_tag)"
      />
    </div>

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

    <CanvasMinimap
      v-if="minimapOpen"
      :viewport-width="viewportSize.width"
      :viewport-height="viewportSize.height"
      :cam-x="camX"
      :cam-y="camY"
      :zoom="zoom"
      :section-rects="minimapSectionRects"
      :item-rects="minimapItemRects"
      @pan-to-world="panToWorldPoint"
      @zoom-out="zoomByCenter(0.8)"
      @zoom-in="zoomByCenter(1.25)"
      @fit-all="fitAll()"
    />

    <CanvasToolbar
      v-model:search="canvasSearch"
      :zoom="zoom"
      :minimap-open="minimapOpen"
      @zoom-out="zoomByCenter(0.8)"
      @zoom-in="zoomByCenter(1.25)"
      @fit-all="fitAll()"
      @create-section="createSectionAtCenter"
      @search-enter="focusFirstSearchMatch"
      @open-auto-organize="emit('openAutoOrganize')"
      @toggle-minimap="toggleMinimap"
    />

    <CanvasUnplacedTray
      :items="unplacedItems"
      :open="trayOpen"
      @open-tray="openTray"
      @close-tray="trayOpen = false"
      @place-item="placeUnplacedItem"
      @place-all="placeAllUnplaced"
    />
  </div>
</template>
