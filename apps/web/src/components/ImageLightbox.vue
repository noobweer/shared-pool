<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { useEventListener } from '@vueuse/core'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, ref, watch } from 'vue'
import IconButton from '@/components/ui/IconButton.vue'
import {
  pinchDistance,
  safeReleasePointerCapture,
  safeSetPointerCapture,
} from '@/composables/usePinchZoom'
import { resolveMediaUrl } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarMagniferZoomInLinear from '~icons/solar/magnifer-zoom-in-linear'
import SolarMagniferZoomOutLinear from '~icons/solar/magnifer-zoom-out-linear'
import SolarRestartLinear from '~icons/solar/restart-linear'

const MIN_ZOOM = 0.5
const MAX_ZOOM = 4

const props = defineProps<{
  item: Item | null
}>()

const emit = defineEmits<{
  close: []
}>()

const isOpen = computed({
  get: () => props.item !== null,
  set: (v) => {
    if (!v) emit('close')
  },
})

const zoom = ref(1)
const panX = ref(0)
const panY = ref(0)
const dragging = ref(false)
const imgFailed = ref(false)
let activePointerId: number | null = null
let startX = 0
let startY = 0
let originX = 0
let originY = 0
const touchPoints = new Map<number, { x: number; y: number }>()
let pinchPrevDist = 0

watch(
  () => props.item,
  () => {
    zoom.value = 1
    panX.value = 0
    panY.value = 0
    dragging.value = false
    imgFailed.value = false
    activePointerId = null
    touchPoints.clear()
    pinchPrevDist = 0
  },
)

function clampZoom(v: number) {
  return Math.min(Math.max(v, MIN_ZOOM), MAX_ZOOM)
}

function clampPan(x: number, y: number, z: number) {
  if (z <= 1) return { x: 0, y: 0 }
  const maxX = Math.max(0, (window.innerWidth * (z - 1)) / 2)
  const maxY = Math.max(0, (window.innerHeight * (z - 1)) / 2)
  return {
    x: Math.min(Math.max(x, -maxX), maxX),
    y: Math.min(Math.max(y, -maxY), maxY),
  }
}

function zoomBy(delta: number) {
  zoom.value = clampZoom(Number((zoom.value + delta).toFixed(2)))
  const clamped = clampPan(panX.value, panY.value, zoom.value)
  panX.value = clamped.x
  panY.value = clamped.y
}

function resetView() {
  zoom.value = 1
  panX.value = 0
  panY.value = 0
}

function toggleDoubleClick() {
  if (zoom.value > 1) {
    resetView()
  } else {
    zoom.value = 2
  }
}

function onWheel(e: WheelEvent) {
  e.preventDefault()
  zoomBy(e.deltaY < 0 ? 0.25 : -0.25)
}

function onPointerDown(e: PointerEvent) {
  if (e.pointerType === 'touch') {
    touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (touchPoints.size === 2) {
      dragging.value = false
      if (activePointerId !== null) {
        safeReleasePointerCapture(e.currentTarget as HTMLElement, activePointerId)
        activePointerId = null
      }
      const pts = Array.from(touchPoints.values())
      pinchPrevDist = pinchDistance(pts[0]!, pts[1]!)
      return
    }
    if (touchPoints.size > 2) {
      pinchPrevDist = 0
      return
    }
  }
  if (e.button !== 0 || zoom.value <= 1 || activePointerId !== null) return
  activePointerId = e.pointerId
  dragging.value = true
  startX = e.clientX
  startY = e.clientY
  originX = panX.value
  originY = panY.value
  safeSetPointerCapture(e.currentTarget as HTMLElement, e.pointerId)
}

function onPointerMove(e: PointerEvent) {
  if (e.pointerType === 'touch' && touchPoints.has(e.pointerId)) {
    touchPoints.set(e.pointerId, { x: e.clientX, y: e.clientY })
    if (touchPoints.size === 2) {
      const pts = Array.from(touchPoints.values())
      const dist = pinchDistance(pts[0]!, pts[1]!)
      if (pinchPrevDist > 10 && dist > 10) {
        zoom.value = clampZoom(Number((zoom.value * (dist / pinchPrevDist)).toFixed(3)))
        const clamped = clampPan(panX.value, panY.value, zoom.value)
        panX.value = clamped.x
        panY.value = clamped.y
      }
      pinchPrevDist = dist
      return
    }
  }
  if (!dragging.value || e.pointerId !== activePointerId) return
  const clamped = clampPan(
    originX + (e.clientX - startX),
    originY + (e.clientY - startY),
    zoom.value,
  )
  panX.value = clamped.x
  panY.value = clamped.y
}

function endPointer(e: PointerEvent) {
  if (e.pointerType === 'touch') {
    touchPoints.delete(e.pointerId)
    if (touchPoints.size === 2) {
      const pts = Array.from(touchPoints.values())
      pinchPrevDist = pinchDistance(pts[0]!, pts[1]!)
      return
    }
    if (touchPoints.size < 2) {
      pinchPrevDist = 0
    }
    if (touchPoints.size === 1 && zoom.value > 1) {
      const [remId, remPt] = Array.from(touchPoints.entries())[0]!
      activePointerId = remId
      dragging.value = true
      startX = remPt.x
      startY = remPt.y
      originX = panX.value
      originY = panY.value
      return
    }
  }
  if (e.pointerId !== activePointerId) return
  dragging.value = false
  activePointerId = null
  safeReleasePointerCapture(e.currentTarget as HTMLElement, e.pointerId)
}

useEventListener(
  window,
  'keydown',
  (e: KeyboardEvent) => {
    if (!props.item) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopPropagation()
      emit('close')
      return
    }
    if (e.ctrlKey || e.metaKey || e.altKey) return
    if (e.key === '+' || e.key === '=') zoomBy(0.25)
    if (e.key === '-') zoomBy(-0.25)
    if (e.key === '0') resetView()
  },
  { capture: true },
)
</script>

<template>
  <DialogRoot v-model:open="isOpen">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-lightbox)] bg-black/90 backdrop-blur-sm"
      />
      <DialogContent
        tabindex="-1"
        aria-label="Image preview"
        class="sp-modal-content pointer-events-auto fixed inset-0 z-[var(--z-lightbox)] flex items-center justify-center focus:outline-none"
        @open-auto-focus.prevent="($event.currentTarget as HTMLElement)?.focus()"
        @pointerdown.stop
        @click.self.stop="emit('close')"
        @wheel.prevent="onWheel"
      >
        <DialogTitle class="sr-only">
          {{ item?.title ? `Preview: ${item.title}` : 'Image preview' }}
        </DialogTitle>

        <!-- Floating zoom controls (safe-area aware) -->
        <div
          class="sp-pill pointer-events-auto fixed bottom-[max(20px,env(safe-area-inset-bottom))] left-1/2 z-10 flex -translate-x-1/2 items-center gap-1 rounded-full px-2 py-1"
        >
          <IconButton
            label="Zoom out"
            shortcut="-"
            size="sm"
            :disabled="zoom <= MIN_ZOOM"
            @click="zoomBy(-0.25)"
          >
            <SolarMagniferZoomOutLinear aria-hidden="true" class="size-4" />
          </IconButton>
          <span class="min-w-[44px] text-center font-mono text-[11px] tabular-nums">
            {{ Math.round(zoom * 100) }}%
          </span>
          <IconButton
            label="Zoom in"
            shortcut="+"
            size="sm"
            :disabled="zoom >= MAX_ZOOM"
            @click="zoomBy(0.25)"
          >
            <SolarMagniferZoomInLinear aria-hidden="true" class="size-4" />
          </IconButton>
          <IconButton
            label="Reset zoom"
            shortcut="0"
            size="sm"
            :disabled="zoom === 1 && panX === 0 && panY === 0"
            @click="resetView"
          >
            <SolarRestartLinear aria-hidden="true" class="size-4" />
          </IconButton>
        </div>

        <div
          class="pointer-events-auto fixed top-[max(16px,env(safe-area-inset-top))] right-4 z-10"
          @pointerdown.stop
        >
          <IconButton
            label="Close image preview"
            shortcut="Esc"
            class="sp-pill rounded-full"
            @click.stop="emit('close')"
          >
            <SolarCloseCircleLinear aria-hidden="true" class="size-5" />
          </IconButton>
        </div>

        <div v-if="item" class="flex items-center justify-center">
          <div
            v-if="imgFailed"
            class="rounded-2xl bg-[var(--bg-surface)] px-6 py-5 text-center text-[13.5px] text-[var(--fg-secondary)]"
          >
            Preview image could not be loaded.
          </div>
          <img
            v-else
            :src="resolveMediaUrl(item.media_url || item.thumb_url)"
            :alt="item.title"
            draggable="false"
            class="max-h-[90dvh] max-w-[92vw] touch-none select-none object-contain"
            :class="zoom > 1 ? (dragging ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-zoom-in'"
            :style="{
              transform: `translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`,
              transition: dragging ? 'none' : 'transform 160ms var(--ease-out)',
            }"
            @error="imgFailed = true"
            @dblclick="toggleDoubleClick"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="endPointer"
            @pointercancel="endPointer"
            @lostpointercapture="endPointer"
          />
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
