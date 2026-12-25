import { useEventListener, useResizeObserver } from '@vueuse/core'
import { type Ref, onBeforeUnmount, reactive, ref, watch } from 'vue'
import {
  clampZoom,
  computeFitCamera,
  type ItemRect,
  loadSavedCamera,
  normalizeWheelDelta,
  saveCamera,
  type SectionRect,
} from '@/components/canvas/canvasMath'
import {
  pinchDistance,
  pinchMidpoint,
  safeReleasePointerCapture,
  safeSetPointerCapture,
} from '@/composables/usePinchZoom'

interface UseCanvasCameraOptions {
  spaceId: Ref<string>
  viewportRef: Ref<HTMLElement | null>
  getSectionRects: () => SectionRect[]
  getItemRects: () => ItemRect[]
  hasOpenOverlay: () => boolean
  onCancelActiveDrag: () => void
}

function isInteractiveOrEditable(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  return Boolean(
    el.closest('button, a, input, textarea, select, summary, [contenteditable], [role="button"]'),
  )
}

export function useCanvasCamera(opts: UseCanvasCameraOptions) {
  const viewportSize = reactive({ width: 0, height: 0 })
  const camX = ref(0)
  const camY = ref(0)
  const zoom = ref(1)
  const spaceHeld = ref(false)
  const isPanning = ref(false)

  let activePanPointerId: number | null = null
  let panStartX = 0
  let panStartY = 0
  let panOrigX = 0
  let panOrigY = 0
  const touchPoints = new Map<number, { x: number; y: number }>()
  let pinchPrevDist = 0

  let camSaveTimer: ReturnType<typeof setTimeout> | null = null
  let pendingSave: { sid: string; x: number; y: number; z: number } | null = null

  function flushPendingCamera() {
    if (camSaveTimer !== null) {
      clearTimeout(camSaveTimer)
      camSaveTimer = null
    }
    if (pendingSave) {
      saveCamera(pendingSave.sid, pendingSave.x, pendingSave.y, pendingSave.z)
      pendingSave = null
    }
  }

  function scheduleSaveCamera() {
    if (camSaveTimer !== null) clearTimeout(camSaveTimer)
    pendingSave = { sid: opts.spaceId.value, x: camX.value, y: camY.value, z: zoom.value }
    camSaveTimer = setTimeout(() => {
      camSaveTimer = null
      if (pendingSave) {
        saveCamera(pendingSave.sid, pendingSave.x, pendingSave.y, pendingSave.z)
        pendingSave = null
      }
    }, 250)
  }

  useResizeObserver(opts.viewportRef, (entries) => {
    const rect = entries[0]?.contentRect
    if (rect) {
      viewportSize.width = rect.width
      viewportSize.height = rect.height
    }
  })

  watch(
    opts.spaceId,
    (sid) => {
      flushPendingCamera()
      resetInteractions()
      const saved = loadSavedCamera(sid)
      camX.value = saved.x
      camY.value = saved.y
      zoom.value = saved.z
    },
    { immediate: true },
  )

  function zoomAtScreenPoint(nextZoom: number, clientX: number, clientY: number) {
    const el = opts.viewportRef.value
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
    const el = opts.viewportRef.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    zoomAtScreenPoint(zoom.value * factor, rect.left + rect.width / 2, rect.top + rect.height / 2)
  }

  function resetZoom() {
    const el = opts.viewportRef.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    zoomAtScreenPoint(1, rect.left + rect.width / 2, rect.top + rect.height / 2)
  }

  function fitAll(persist = true) {
    const el = opts.viewportRef.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    if (rect.width <= 0 || rect.height <= 0) return
    const next = computeFitCamera(
      rect.width,
      rect.height,
      opts.getSectionRects(),
      opts.getItemRects(),
    )
    zoom.value = next.z
    camX.value = next.x
    camY.value = next.y
    if (persist) scheduleSaveCamera()
  }

  function panToWorldPoint(worldX: number, worldY: number) {
    const el = opts.viewportRef.value
    if (!el) return
    const rect = el.getBoundingClientRect()
    camX.value = rect.width / 2 - worldX * zoom.value
    camY.value = rect.height / 2 - worldY * zoom.value
    scheduleSaveCamera()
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

  function resetInteractions() {
    spaceHeld.value = false
    isPanning.value = false
    if (activePanPointerId !== null) {
      safeReleasePointerCapture(opts.viewportRef.value, activePanPointerId)
      activePanPointerId = null
    }
    touchPoints.clear()
    pinchPrevDist = 0
  }

  function onViewportPointerDown(e: PointerEvent) {
    if (e.pointerType === 'touch') {
      touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
      if (touchPoints.size === 2) {
        opts.onCancelActiveDrag()
        if (activePanPointerId !== null) {
          safeReleasePointerCapture(opts.viewportRef.value, activePanPointerId)
          activePanPointerId = null
        }
        isPanning.value = false
        const pts = Array.from(touchPoints.values())
        if (pts.length === 2 && pts[0] && pts[1]) {
          pinchPrevDist = pinchDistance(pts[0], pts[1])
        }
        return
      }
      if (touchPoints.size > 2) {
        pinchPrevDist = 0
        return
      }
    }

    if (activePanPointerId !== null) return
    const target = e.target as HTMLElement
    const isBg = target === opts.viewportRef.value || target.dataset.canvasBg === 'true'
    if (e.button === 1 || (e.button === 0 && (spaceHeld.value || isBg))) {
      e.preventDefault()
      activePanPointerId = e.pointerId
      isPanning.value = true
      panStartX = e.clientX
      panStartY = e.clientY
      panOrigX = camX.value
      panOrigY = camY.value
      safeSetPointerCapture(opts.viewportRef.value, e.pointerId)
    }
  }

  function onViewportPointerMove(e: PointerEvent) {
    if (e.pointerType === 'touch' && touchPoints.has(e.pointerId)) {
      touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
      if (touchPoints.size === 2) {
        const pts = Array.from(touchPoints.values())
        if (pts.length === 2 && pts[0] && pts[1]) {
          const dist = pinchDistance(pts[0], pts[1])
          if (pinchPrevDist > 10 && dist > 10) {
            const mid = pinchMidpoint(pts[0], pts[1])
            zoomAtScreenPoint(zoom.value * (dist / pinchPrevDist), mid.x, mid.y)
          }
          pinchPrevDist = dist
        }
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
      if (touchPoints.size === 2) {
        const pts = Array.from(touchPoints.values())
        pinchPrevDist = pts.length === 2 && pts[0] && pts[1] ? pinchDistance(pts[0], pts[1]) : 0
        return
      }
      if (touchPoints.size < 2) {
        pinchPrevDist = 0
      }
      if (touchPoints.size === 1) {
        const remaining = Array.from(touchPoints.entries())[0]
        if (remaining) {
          const [remId, remPt] = remaining
          activePanPointerId = remId
          isPanning.value = true
          panStartX = remPt.x
          panStartY = remPt.y
          panOrigX = camX.value
          panOrigY = camY.value
          safeSetPointerCapture(opts.viewportRef.value, remId)
        }
        return
      }
    }
    if (!isPanning.value || e.pointerId !== activePanPointerId) return
    isPanning.value = false
    activePanPointerId = null
    safeReleasePointerCapture(opts.viewportRef.value, e.pointerId)
    scheduleSaveCamera()
  }

  function onViewportLostPointerCapture(e: PointerEvent) {
    if (!isPanning.value || e.pointerId !== activePanPointerId) return
    isPanning.value = false
    activePanPointerId = null
    scheduleSaveCamera()
  }

  useEventListener(window, 'keydown', (e: KeyboardEvent) => {
    if (
      e.code === 'Space' &&
      !e.defaultPrevented &&
      !isInteractiveOrEditable(e.target) &&
      !opts.hasOpenOverlay()
    ) {
      e.preventDefault()
      spaceHeld.value = true
    }
  })
  useEventListener(window, 'keyup', (e: KeyboardEvent) => {
    if (e.code === 'Space') spaceHeld.value = false
  })
  useEventListener(window, 'blur', () => {
    resetInteractions()
    opts.onCancelActiveDrag()
  })

  onBeforeUnmount(() => {
    flushPendingCamera()
  })

  return {
    viewportSize,
    camX,
    camY,
    zoom,
    spaceHeld,
    isPanning,
    touchPoints,
    zoomAtScreenPoint,
    zoomByCenter,
    resetZoom,
    fitAll,
    panToWorldPoint,
    onWheel,
    onViewportPointerDown,
    onViewportPointerMove,
    onViewportPointerEnd,
    onViewportLostPointerCapture,
    scheduleSaveCamera,
    resetInteractions,
  }
}
