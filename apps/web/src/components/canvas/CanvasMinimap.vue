<script setup lang="ts">
import { computed, ref } from 'vue'
import type { Rect2D } from '@/components/canvas/canvasMath'
import IconButton from '@/components/ui/IconButton.vue'
import SolarFullScreenSquareLinear from '~icons/solar/full-screen-square-linear'
import SolarMagniferZoomInLinear from '~icons/solar/magnifer-zoom-in-linear'
import SolarMagniferZoomOutLinear from '~icons/solar/magnifer-zoom-out-linear'

const MINIMAP_W = 196
const MINIMAP_H = 128

const props = defineProps<{
  viewportWidth: number
  viewportHeight: number
  camX: number
  camY: number
  zoom: number
  sectionRects: Array<Rect2D & { id: string }>
  itemRects: Array<Rect2D & { id: string }>
}>()

const emit = defineEmits<{
  panToWorld: [worldX: number, worldY: number]
  zoomOut: []
  zoomIn: []
  fitAll: []
}>()

const minimapRef = ref<HTMLElement | null>(null)
let activePointerId: number | null = null

const model = computed(() => {
  const vw = props.viewportWidth || 390
  const vh = props.viewportHeight || 800
  const vpWorld: Rect2D = {
    x: -props.camX / props.zoom,
    y: -props.camY / props.zoom,
    w: vw / props.zoom,
    h: vh / props.zoom,
  }

  let minX = vpWorld.x
  let minY = vpWorld.y
  let maxX = vpWorld.x + vpWorld.w
  let maxY = vpWorld.y + vpWorld.h

  for (const r of props.sectionRects) {
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.w)
    maxY = Math.max(maxY, r.y + r.h)
  }
  for (const r of props.itemRects) {
    minX = Math.min(minX, r.x)
    minY = Math.min(minY, r.y)
    maxX = Math.max(maxX, r.x + r.w)
    maxY = Math.max(maxY, r.y + r.h)
  }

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

  const mapRect = (r: Rect2D) => ({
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
    sections: props.sectionRects.map((s) => ({ id: s.id, ...mapRect(s) })),
    items: props.itemRects.map((i) => ({ id: i.id, ...mapRect(i) })),
    viewport: mapRect(vpWorld),
  }
})

function emitWorldFromEvent(e: PointerEvent) {
  const el = minimapRef.value
  if (!el) return
  const rect = el.getBoundingClientRect()
  const m = model.value
  const worldX = m.minX + (e.clientX - rect.left - m.offX) / m.scale
  const worldY = m.minY + (e.clientY - rect.top - m.offY) / m.scale
  emit('panToWorld', worldX, worldY)
}

function onPointerDown(e: PointerEvent) {
  if (e.button !== 0 || activePointerId !== null) return
  e.stopPropagation()
  activePointerId = e.pointerId
  try {
    ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
  } catch {
    // ignore capture failure
  }
  emitWorldFromEvent(e)
}

function onPointerMove(e: PointerEvent) {
  if (activePointerId === null || e.pointerId !== activePointerId) return
  emitWorldFromEvent(e)
}

function onPointerEnd(e: PointerEvent) {
  if (activePointerId === null || e.pointerId !== activePointerId) return
  activePointerId = null
  try {
    const el = e.currentTarget as HTMLElement
    if (el.hasPointerCapture(e.pointerId)) el.releasePointerCapture(e.pointerId)
  } catch {
    // ignore
  }
}

function onKeydown(e: KeyboardEvent) {
  const step = e.shiftKey ? 320 : 120
  const vw = props.viewportWidth || 390
  const vh = props.viewportHeight || 800
  const centerX = (-props.camX + vw / 2) / props.zoom
  const centerY = (-props.camY + vh / 2) / props.zoom
  switch (e.key) {
    case 'ArrowLeft':
      e.preventDefault()
      emit('panToWorld', centerX - step / props.zoom, centerY)
      break
    case 'ArrowRight':
      e.preventDefault()
      emit('panToWorld', centerX + step / props.zoom, centerY)
      break
    case 'ArrowUp':
      e.preventDefault()
      emit('panToWorld', centerX, centerY - step / props.zoom)
      break
    case 'ArrowDown':
      e.preventDefault()
      emit('panToWorld', centerX, centerY + step / props.zoom)
      break
  }
}
</script>

<template>
  <div
    class="sp-overlay sp-pop-content fixed right-[max(0.75rem,env(safe-area-inset-right))] bottom-[calc(max(14px,env(safe-area-inset-bottom))+56px)] z-[var(--z-chrome)] overflow-hidden rounded-2xl p-2 md:right-[max(1.5rem,env(safe-area-inset-right))] md:bottom-[70px]"
    @pointerdown.stop
  >
    <div class="mb-1.5 flex items-center justify-between gap-2 px-1">
      <span class="text-[11px] font-medium text-[var(--fg-muted)]">Minimap</span>
      <div class="flex items-center gap-0.5">
        <IconButton label="Zoom out" size="sm" class="size-7 rounded-lg" @click="emit('zoomOut')">
          <SolarMagniferZoomOutLinear aria-hidden="true" class="size-3.5" />
        </IconButton>
        <IconButton label="Zoom in" size="sm" class="size-7 rounded-lg" @click="emit('zoomIn')">
          <SolarMagniferZoomInLinear aria-hidden="true" class="size-3.5" />
        </IconButton>
        <IconButton label="Fit all" size="sm" class="size-7 rounded-lg" @click="emit('fitAll')">
          <SolarFullScreenSquareLinear aria-hidden="true" class="size-3.5" />
        </IconButton>
      </div>
    </div>

    <div
      ref="minimapRef"
      tabindex="0"
      role="application"
      aria-label="Canvas minimap — drag or use arrow keys to pan"
      class="relative cursor-crosshair touch-none overflow-hidden rounded-xl bg-[var(--bg-subtle)]"
      :style="{ width: `${MINIMAP_W}px`, height: `${MINIMAP_H}px` }"
      @pointerdown="onPointerDown"
      @pointermove="onPointerMove"
      @pointerup="onPointerEnd"
      @pointercancel="onPointerEnd"
      @lostpointercapture="onPointerEnd"
      @keydown="onKeydown"
    >
      <div
        v-for="s in model.sections"
        :key="`mm-sec-${s.id}`"
        class="pointer-events-none absolute rounded-[3px] border border-[var(--border-strong)] bg-[var(--bg-hover)]"
        :style="{ left: `${s.x}px`, top: `${s.y}px`, width: `${s.w}px`, height: `${s.h}px` }"
      />
      <div
        v-for="it in model.items"
        :key="`mm-it-${it.id}`"
        class="pointer-events-none absolute rounded-[2px] bg-[var(--fg-secondary)]/75"
        :style="{ left: `${it.x}px`, top: `${it.y}px`, width: `${it.w}px`, height: `${it.h}px` }"
      />
      <div
        class="pointer-events-none absolute rounded-[3px] border border-[var(--focus-ring)] bg-[var(--accent-tint)]"
        :style="{
          left: `${model.viewport.x}px`,
          top: `${model.viewport.y}px`,
          width: `${model.viewport.w}px`,
          height: `${model.viewport.h}px`,
        }"
      />
    </div>
  </div>
</template>
