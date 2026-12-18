<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { useEventListener } from '@vueuse/core'
import { ref, watch } from 'vue'
import IconButton from '@/components/ui/IconButton.vue'
import { resolveMediaUrl } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarMagniferZoomInLinear from '~icons/solar/magnifer-zoom-in-linear'
import SolarMagniferZoomOutLinear from '~icons/solar/magnifer-zoom-out-linear'
import SolarRestartLinear from '~icons/solar/restart-linear'

const props = defineProps<{
  item: Item | null
}>()

const emit = defineEmits<{
  close: []
}>()

const zoom = ref(1)
const panX = ref(0)
const panY = ref(0)
const dragging = ref(false)
let activePointerId: number | null = null
let startX = 0
let startY = 0
let originX = 0
let originY = 0

watch(
  () => props.item,
  () => {
    zoom.value = 1
    panX.value = 0
    panY.value = 0
    dragging.value = false
    activePointerId = null
  },
)

function clampZoom(v: number) {
  return Math.min(Math.max(v, 0.5), 4)
}

function zoomBy(delta: number) {
  zoom.value = clampZoom(Number((zoom.value + delta).toFixed(2)))
  if (zoom.value <= 1) {
    panX.value = 0
    panY.value = 0
  }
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
  if (zoom.value <= 1 || activePointerId !== null) return
  activePointerId = e.pointerId
  dragging.value = true
  startX = e.clientX
  startY = e.clientY
  originX = panX.value
  originY = panY.value
  ;(e.currentTarget as HTMLElement).setPointerCapture(e.pointerId)
}

function onPointerMove(e: PointerEvent) {
  if (!dragging.value || e.pointerId !== activePointerId) return
  panX.value = originX + (e.clientX - startX)
  panY.value = originY + (e.clientY - startY)
}

function endPointer(e: PointerEvent) {
  if (e.pointerId !== activePointerId) return
  dragging.value = false
  activePointerId = null
  try {
    ;(e.currentTarget as HTMLElement).releasePointerCapture(e.pointerId)
  } catch {
    // ignore
  }
}

useEventListener(
  window,
  'keydown',
  (e: KeyboardEvent) => {
    if (!props.item) return
    if (e.key === 'Escape') {
      e.preventDefault()
      e.stopImmediatePropagation()
      emit('close')
    }
    if (e.key === '+' || e.key === '=') zoomBy(0.25)
    if (e.key === '-') zoomBy(-0.25)
    if (e.key === '0') resetView()
  },
  { capture: true },
)
</script>

<template>
  <Teleport to="body">
    <Transition name="sp-lightbox">
      <div
        v-if="item"
        role="dialog"
        aria-modal="true"
        aria-label="Image preview"
        class="pointer-events-auto fixed inset-0 z-[var(--z-lightbox)] flex items-center justify-center bg-black/90 backdrop-blur-sm"
        @pointerdown.stop
        @click.self.stop="emit('close')"
        @wheel.prevent="onWheel"
      >
        <!-- Floating zoom controls -->
        <div
          class="sp-pill pointer-events-auto fixed bottom-5 left-1/2 z-10 flex -translate-x-1/2 items-center gap-1 rounded-full px-2 py-1"
        >
          <IconButton label="Zoom out" shortcut="-" size="sm" @click="zoomBy(-0.25)">
            <SolarMagniferZoomOutLinear aria-hidden="true" class="size-4" />
          </IconButton>
          <span class="min-w-[44px] text-center font-mono text-[11px] tabular-nums">
            {{ Math.round(zoom * 100) }}%
          </span>
          <IconButton label="Zoom in" shortcut="+" size="sm" @click="zoomBy(0.25)">
            <SolarMagniferZoomInLinear aria-hidden="true" class="size-4" />
          </IconButton>
          <IconButton label="Reset zoom" shortcut="0" size="sm" @click="resetView">
            <SolarRestartLinear aria-hidden="true" class="size-4" />
          </IconButton>
        </div>

        <div class="pointer-events-auto fixed top-4 right-4 z-10" @pointerdown.stop>
          <IconButton
            label="Close image preview"
            shortcut="Esc"
            class="sp-pill rounded-full"
            @click.stop="emit('close')"
          >
            <SolarCloseCircleLinear aria-hidden="true" class="size-5" />
          </IconButton>
        </div>

        <div class="sp-lightbox-stage flex items-center justify-center">
          <img
            :src="resolveMediaUrl(item.media_url || item.thumb_url)"
            :alt="item.title"
            draggable="false"
            class="max-h-[90dvh] max-w-[92vw] touch-none select-none object-contain"
            :class="zoom > 1 ? (dragging ? 'cursor-grabbing' : 'cursor-grab') : 'cursor-zoom-in'"
            :style="{
              transform: `translate3d(${panX}px, ${panY}px, 0) scale(${zoom})`,
              transition: dragging ? 'none' : 'transform 160ms var(--ease-out)',
            }"
            @dblclick="toggleDoubleClick"
            @pointerdown="onPointerDown"
            @pointermove="onPointerMove"
            @pointerup="endPointer"
            @pointercancel="endPointer"
          />
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
