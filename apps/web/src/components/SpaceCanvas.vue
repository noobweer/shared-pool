<script setup lang="ts">
import type { Item, Section } from '@shared-pool/api-client'
import { computed, nextTick, onBeforeUnmount, ref, toRef, watch } from 'vue'
import { toast } from 'vue-sonner'
import CanvasItemCard from '@/components/canvas/CanvasItemCard.vue'
import CanvasMinimap from '@/components/canvas/CanvasMinimap.vue'
import CanvasSectionNode from '@/components/canvas/CanvasSectionNode.vue'
import CanvasToolbar from '@/components/canvas/CanvasToolbar.vue'
import CanvasUnplacedTray from '@/components/canvas/CanvasUnplacedTray.vue'
import {
  clampZoom,
  DEFAULT_CARD_W,
  EST_CARD_H,
  itemMatchesSearch,
} from '@/components/canvas/canvasMath'
import { useCanvasCamera } from '@/composables/useCanvasCamera'
import { useCanvasDrag } from '@/composables/useCanvasDrag'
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
const canvasSearch = ref('')
const highlightedId = ref<string | null>(null)
const trayOpen = ref(typeof window !== 'undefined' ? window.innerWidth >= 768 : true)
const minimapOpen = ref(false)
const autoFramedSpaceId = ref<string | null>(null)
const editingSectionId = ref<string | null>(null)
const sectionTitleDraft = ref('')
let highlightTimer: ReturnType<typeof setTimeout> | null = null

const spaceIdRef = toRef(props, 'spaceId')
const itemsRef = toRef(props, 'items')
const sectionsRef = toRef(props, 'sections')

const placedItems = computed(() => props.items.filter((i) => i.canvas_placed))
const unplacedItems = computed(() => props.items.filter((i) => !i.canvas_placed))
const searchTerm = computed(() => canvasSearch.value.trim().toLowerCase())
const matchingPlaced = computed(() =>
  placedItems.value.filter((it) => itemMatchesSearch(it, searchTerm.value)),
)

const cam = useCanvasCamera({
  spaceId: spaceIdRef,
  viewportRef,
  getSectionRects: () => props.sections.map((s) => drag.getSectionRect(s)),
  getItemRects: () => placedItems.value.map((it) => drag.getItemRect(it)),
  hasOpenOverlay: () => app.hasOpenOverlay,
  onCancelActiveDrag: () => drag.cancelActiveDrag(),
})

const drag = useCanvasDrag({
  spaceId: spaceIdRef,
  items: itemsRef,
  sections: sectionsRef,
  placedItems,
  zoom: cam.zoom,
  spaceHeld: cam.spaceHeld,
  touchCount: () => cam.touchPoints.size,
  onOpenItem: (id) => emit('openItem', id),
  onRefresh: () => emit('refresh'),
})

function toggleMinimap() {
  minimapOpen.value = !minimapOpen.value
  if (minimapOpen.value && cam.viewportSize.width < 1024) {
    trayOpen.value = false
  }
}

function openTray() {
  trayOpen.value = true
  if (cam.viewportSize.width < 1024) {
    minimapOpen.value = false
  }
}

const minimapSectionRects = computed(() =>
  props.sections.map((s) => {
    const r = drag.getSectionRect(s)
    return { id: s.id, x: r.x, y: r.y, w: r.width, h: r.height }
  }),
)

const minimapItemRects = computed(() =>
  placedItems.value.map((it) => {
    const r = drag.getItemRect(it)
    return { id: it.id, x: r.x, y: r.y, w: r.w, h: EST_CARD_H }
  }),
)

watch(spaceIdRef, () => {
  autoFramedSpaceId.value = null
  editingSectionId.value = null
})

watch(
  [
    spaceIdRef,
    () => placedItems.value.length,
    () => props.sections.length,
    () => cam.viewportSize.width,
  ],
  ([sid, placedCount, secCount, vw]) => {
    if (vw <= 0 || autoFramedSpaceId.value === sid) return
    if (placedCount === 0 && secCount === 0) return
    autoFramedSpaceId.value = sid
    nextTick(() => cam.fitAll(false))
  },
  { immediate: true },
)

let unmounted = false

onBeforeUnmount(() => {
  unmounted = true
  if (highlightTimer !== null) {
    clearTimeout(highlightTimer)
    highlightTimer = null
  }
})

function focusItem(it: Item) {
  const r = drag.getItemRect(it)
  cam.zoom.value = clampZoom(Math.max(cam.zoom.value, 0.95))
  cam.panToWorldPoint(r.x + r.w / 2, r.y + 120)
  highlightedId.value = it.id
  if (highlightTimer !== null) clearTimeout(highlightTimer)
  highlightTimer = setTimeout(() => {
    highlightTimer = null
    if (highlightedId.value === it.id) highlightedId.value = null
  }, 1800)
}

function focusFirstSearchMatch() {
  const first = matchingPlaced.value[0]
  if (first) focusItem(first)
}

async function createSectionAtCenter() {
  const el = viewportRef.value
  const cx = el ? (el.clientWidth / 2 - cam.camX.value) / cam.zoom.value - 300 : 100
  const cy = el ? (el.clientHeight / 2 - cam.camY.value) / cam.zoom.value - 200 : 120
  autoFramedSpaceId.value = props.spaceId
  try {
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
  } catch {
    toast.error('Failed to create section')
  }
}

function startRenameSection(sec: Section) {
  editingSectionId.value = sec.id
  sectionTitleDraft.value = sec.title
}

async function commitRenameSection(sec: Section) {
  if (editingSectionId.value !== sec.id) return
  const next = sectionTitleDraft.value.trim()
  editingSectionId.value = null
  if (!next || next === sec.title) return
  try {
    const { error } = await api.PATCH('/api/v1/sections/{id}', {
      params: { path: { id: sec.id } },
      body: { title: next },
    })
    if (error) {
      toast.error('Failed to rename section')
      return
    }
    emit('refresh')
  } catch {
    toast.error('Failed to rename section')
  }
}

async function deleteSection(sec: Section) {
  const snapshot = { ...sec }
  const attachedItems = placedItems.value
    .filter((it) => drag.getItemRect(it).sectionId === sec.id)
    .map((it) => {
      const r = drag.getItemRect(it)
      return {
        id: it.id,
        canvas_placed: true,
        canvas_x: r.x,
        canvas_y: r.y,
        canvas_w: r.w || DEFAULT_CARD_W,
      }
    })

  try {
    const { error } = await api.DELETE('/api/v1/sections/{id}', {
      params: { path: { id: sec.id } },
    })
    if (error) {
      toast.error('Failed to remove section')
      return
    }
  } catch {
    toast.error('Failed to remove section')
    return
  }

  emit('refresh')
  toast.success(`Removed section "${snapshot.title}"`, {
    duration: 6000,
    action: {
      label: 'Undo',
      onClick: async () => {
        try {
          const { data: restored, error: restoreErr } = await api.POST(
            '/api/v1/spaces/{space_id}/sections',
            {
              params: { path: { space_id: snapshot.space_id } },
              body: {
                title: snapshot.title,
                x: snapshot.x,
                y: snapshot.y,
                width: snapshot.width,
                height: snapshot.height,
                color: snapshot.color,
              },
            },
          )
          if (restoreErr || !restored) {
            toast.error('Could not restore section')
            return
          }
          if (attachedItems.length > 0) {
            let reattachErr = false
            for (let i = 0; i < attachedItems.length; i += 200) {
              const chunk = attachedItems.slice(i, i + 200)
              const { error: batchErr } = await api.POST('/api/v1/canvas/batch', {
                body: {
                  items: chunk.map((it) => ({
                    ...it,
                    section_id: restored.section.id,
                  })),
                },
              })
              if (batchErr) reattachErr = true
            }
            if (reattachErr) {
              toast.error('Section restored, but items could not be re-attached')
            }
          }
          if (!unmounted && props.spaceId === snapshot.space_id) {
            emit('refresh')
          }
          toast.success(`Restored "${snapshot.title}"`)
        } catch {
          toast.error('Could not restore section')
        }
      },
    },
  })
}

async function placeUnplacedItem(it: Item, idxOffset = 0) {
  const el = viewportRef.value
  const cx = el ? (el.clientWidth / 2 - cam.camX.value) / cam.zoom.value - 140 : 120
  const cy = el ? (el.clientHeight / 2 - cam.camY.value) / cam.zoom.value - 120 : 140
  autoFramedSpaceId.value = props.spaceId
  try {
    const { error } = await api.POST('/api/v1/canvas/batch', {
      body: {
        items: [
          {
            id: it.id,
            canvas_placed: true,
            canvas_x: Math.round(cx + (idxOffset % 3) * 300),
            canvas_y: Math.round(cy + Math.floor(idxOffset / 3) * 260),
            canvas_w: DEFAULT_CARD_W,
          },
        ],
      },
    })
    if (error) {
      toast.error('Failed to place item on canvas')
      return
    }
    emit('refresh')
  } catch {
    toast.error('Failed to place item on canvas')
  }
}

async function placeAllUnplaced() {
  if (unplacedItems.value.length === 0) return
  const el = viewportRef.value
  const baseX = el ? (el.clientWidth / 2 - cam.camX.value) / cam.zoom.value - 420 : 80
  const baseY = el ? (el.clientHeight / 2 - cam.camY.value) / cam.zoom.value - 200 : 120
  autoFramedSpaceId.value = props.spaceId
  const moves = unplacedItems.value.map((it, idx) => ({
    id: it.id,
    canvas_placed: true,
    canvas_x: Math.round(baseX + (idx % 3) * 304),
    canvas_y: Math.round(baseY + Math.floor(idx / 3) * 280),
    canvas_w: DEFAULT_CARD_W,
  }))
  try {
    for (let i = 0; i < moves.length; i += 200) {
      const { error } = await api.POST('/api/v1/canvas/batch', {
        body: { items: moves.slice(i, i + 200) },
      })
      if (error) {
        toast.error('Failed to place items on canvas')
        emit('refresh')
        return
      }
    }
    emit('refresh')
    toast.success(`Placed ${moves.length} item(s) on canvas`)
  } catch {
    toast.error('Failed to place items on canvas')
  }
}

const dotStep = computed(() => Math.max(8, 24 * cam.zoom.value))
const dotOffsetX = computed(
  () => ((cam.camX.value % dotStep.value) + dotStep.value) % dotStep.value,
)
const dotOffsetY = computed(
  () => ((cam.camY.value % dotStep.value) + dotStep.value) % dotStep.value,
)
</script>

<template>
  <div
    ref="viewportRef"
    data-canvas-bg="true"
    class="relative h-dvh w-full touch-none overflow-hidden overscroll-none"
    :class="
      cam.isPanning.value
        ? 'cursor-grabbing'
        : cam.spaceHeld.value
          ? 'cursor-grab'
          : 'cursor-default'
    "
    :style="{ '--inv-zoom': String(1 / cam.zoom.value) }"
    @wheel="cam.onWheel"
    @pointerdown="cam.onViewportPointerDown"
    @pointermove="cam.onViewportPointerMove"
    @pointerup="cam.onViewportPointerEnd"
    @pointercancel="cam.onViewportPointerEnd"
    @lostpointercapture="cam.onViewportLostPointerCapture"
  >
    <!-- Compositor-friendly dot grid layer (pans via transform instead of background repaint) -->
    <div
      aria-hidden="true"
      class="pointer-events-none fixed inset-0 will-change-transform"
      :style="{
        width: `calc(100% + ${dotStep * 2}px)`,
        height: `calc(100% + ${dotStep * 2}px)`,
        top: `${-dotStep}px`,
        left: `${-dotStep}px`,
        backgroundImage: 'radial-gradient(circle, var(--border-strong) 1px, transparent 1px)',
        backgroundSize: `${dotStep}px ${dotStep}px`,
        transform: `translate3d(${dotOffsetX}px, ${dotOffsetY}px, 0)`,
      }"
    />

    <!-- Transformed Infinite World Layer -->
    <div
      data-canvas-bg="true"
      class="absolute top-0 left-0 origin-top-left select-none will-change-transform"
      :style="{
        transform: `translate3d(${cam.camX.value}px, ${cam.camY.value}px, 0) scale(${cam.zoom.value})`,
      }"
    >
      <CanvasSectionNode
        v-for="sec in sections"
        :key="sec.id"
        v-model:title-draft="sectionTitleDraft"
        :section="sec"
        :rect="drag.getSectionRect(sec)"
        :editing="editingSectionId === sec.id"
        :copied="activeCopiedRef === sec.ref_tag"
        @drag-start="drag.onSectionDragStart($event, sec)"
        @resize-start="drag.onSectionResizeStart($event, sec)"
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
        :rect="drag.getItemRect(it)"
        :dragging="drag.draggingItemId.value === it.id"
        :selected="selectedItemId === it.id || highlightedId === it.id"
        :dimmed="Boolean(searchTerm && !itemMatchesSearch(it, searchTerm))"
        :copied="activeCopiedRef === it.ref_tag"
        @pointer-down="drag.onCardPointerDown($event, it)"
        @open="emit('openItem', it.id)"
        @copy-ref="copyRef(it.ref_tag)"
      />
    </div>

    <div
      v-if="placedItems.length === 0 && sections.length === 0"
      class="pointer-events-none fixed top-1/2 left-1/2 w-[min(20rem,calc(100vw-32px))] -translate-x-1/2 -translate-y-1/2 text-center"
    >
      <p
        class="break-words [overflow-wrap:anywhere] text-[14px] font-medium text-[var(--fg-secondary)]"
      >
        {{ spaceName }} canvas is clear
      </p>
      <p class="mt-1 text-[12.5px] text-[var(--fg-muted)] text-pretty">
        Place items from the Unplaced tray, create a Section, or run AI Auto-organize.
      </p>
    </div>

    <CanvasMinimap
      v-if="minimapOpen"
      :viewport-width="cam.viewportSize.width"
      :viewport-height="cam.viewportSize.height"
      :cam-x="cam.camX.value"
      :cam-y="cam.camY.value"
      :zoom="cam.zoom.value"
      :section-rects="minimapSectionRects"
      :item-rects="minimapItemRects"
      @pan-to-world="cam.panToWorldPoint"
      @zoom-out="cam.zoomByCenter(0.8)"
      @zoom-in="cam.zoomByCenter(1.25)"
      @fit-all="cam.fitAll()"
    />

    <CanvasToolbar
      v-model:search="canvasSearch"
      :zoom="cam.zoom.value"
      :minimap-open="minimapOpen"
      @zoom-out="cam.zoomByCenter(0.8)"
      @zoom-in="cam.zoomByCenter(1.25)"
      @reset-zoom="cam.resetZoom()"
      @fit-all="cam.fitAll()"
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
