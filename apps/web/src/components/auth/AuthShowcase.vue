<script setup lang="ts">
import { useClipboard, useElementSize, useResizeObserver } from '@vueuse/core'
import { computed, nextTick, onBeforeUnmount, onMounted, reactive, ref, watch } from 'vue'
import SolarCheckCircleLinear from '~icons/solar/check-circle-linear'
import SolarCodeLinear from '~icons/solar/code-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarListLinear from '~icons/solar/list-linear'
import SolarRestartLinear from '~icons/solar/restart-linear'
import SolarGridLinear from '~icons/solar/widget-4-linear'
import ShowcaseCardArt from './ShowcaseCardArt.vue'
import ShowcaseMcpPanel from './ShowcaseMcpPanel.vue'
import {
  type DemoTab,
  INITIAL_CANVAS_POS,
  SHOWCASE_CARDS,
  SHOWCASE_TABS,
  STAGE_H,
  STAGE_W,
} from './showcaseData'

const activeTab = ref<DemoTab>('library')
const activeMcpIdx = ref(0)
const stageWrapRef = ref<HTMLElement | null>(null)
const tablistRef = ref<HTMLElement | null>(null)
const tabButtons = ref<HTMLButtonElement[]>([])
const { width: wrapWidth } = useElementSize(stageWrapRef)

const stageScale = computed(() => {
  if (!wrapWidth.value || wrapWidth.value >= STAGE_W) return 1
  return Math.max(0.72, wrapWidth.value / STAGE_W)
})

const indicator = reactive({ x: 0, width: 0, ready: false })
let unmounted = false

function syncIndicator() {
  if (unmounted) return
  const idx = SHOWCASE_TABS.findIndex((t) => t.id === activeTab.value)
  const btn = tabButtons.value[idx]
  if (!btn || btn.offsetWidth === 0) {
    indicator.ready = false
    return
  }
  indicator.x = btn.offsetLeft
  indicator.width = btn.offsetWidth
  indicator.ready = true
}

useResizeObserver(tablistRef, syncIndicator)

onMounted(() => {
  nextTick(syncIndicator)
  if (typeof document !== 'undefined' && 'fonts' in document) {
    document.fonts.ready.then(syncIndicator)
  }
})

watch(activeTab, () => {
  nextTick(syncIndicator)
})

function selectTab(id: DemoTab) {
  activeTab.value = id
}

function onTabKeydown(e: KeyboardEvent, idx: number) {
  let nextIdx = idx
  if (e.key === 'ArrowRight') nextIdx = (idx + 1) % SHOWCASE_TABS.length
  else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + SHOWCASE_TABS.length) % SHOWCASE_TABS.length
  else if (e.key === 'Home') nextIdx = 0
  else if (e.key === 'End') nextIdx = SHOWCASE_TABS.length - 1
  else return
  e.preventDefault()
  const next = SHOWCASE_TABS[nextIdx]
  if (!next) return
  activeTab.value = next.id
  tabButtons.value[nextIdx]?.focus()
}

// Copy feedback on Library cards
const { copy, isSupported } = useClipboard({ legacy: true })
const copiedRef = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

async function copyRef(refTag: string) {
  if (!isSupported.value) return
  try {
    await copy(refTag)
  } catch {
    return
  }
  copiedRef.value = refTag
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => {
    copiedRef.value = null
  }, 1400)
}

onBeforeUnmount(() => {
  unmounted = true
  if (copiedTimer) {
    clearTimeout(copiedTimer)
    copiedTimer = null
  }
})

// Spacious Canvas coordinates (preserved across tab morphs)
const canvasPos = reactive(INITIAL_CANVAS_POS.map((p) => ({ ...p })))
const draggingIdx = ref<number | null>(null)
const hasMovedCanvas = ref(false)
let didDrag = false
let zCounter = 5
let dragStartX = 0
let dragStartY = 0
let originX = 0
let originY = 0

function onCardPointerDown(e: PointerEvent, idx: number) {
  if (activeTab.value !== 'canvas' || e.button !== 0) return
  e.preventDefault()
  const el = e.currentTarget as HTMLElement | null
  try {
    el?.setPointerCapture(e.pointerId)
  } catch {
    // ignore pointer capture failures on synthetic events
  }
  draggingIdx.value = idx
  didDrag = false
  zCounter += 1
  const pos = canvasPos[idx]
  if (!pos) return
  pos.z = zCounter
  dragStartX = e.clientX
  dragStartY = e.clientY
  originX = pos.x
  originY = pos.y
}

function onCardPointerMove(e: PointerEvent, idx: number) {
  if (draggingIdx.value !== idx) return
  const pos = canvasPos[idx]
  if (!pos) return
  const scale = stageScale.value || 1
  const dx = (e.clientX - dragStartX) / scale
  const dy = (e.clientY - dragStartY) / scale
  pos.x = Math.min(Math.max(12, Math.round(originX + dx)), STAGE_W - 208)
  pos.y = Math.min(Math.max(30, Math.round(originY + dy)), STAGE_H - 166)
  if (Math.abs(dx) > 4 || Math.abs(dy) > 4) {
    didDrag = true
    hasMovedCanvas.value = true
  }
}

function onCardPointerUp(e: PointerEvent, idx: number) {
  if (draggingIdx.value !== idx) return
  const el = e.currentTarget as HTMLElement | null
  try {
    if (el?.hasPointerCapture(e.pointerId)) {
      el.releasePointerCapture(e.pointerId)
    }
  } catch {
    // ignore
  }
  draggingIdx.value = null
}

function resetCanvas() {
  INITIAL_CANVAS_POS.forEach((init, i) => {
    const pos = canvasPos[i]
    if (!pos) return
    pos.x = init.x
    pos.y = init.y
    pos.z = init.z
  })
  hasMovedCanvas.value = false
}

function onCardClick(idx: number) {
  if (didDrag) {
    didDrag = false
    return
  }
  const card = SHOWCASE_CARDS[idx]
  if (!card) return
  if (activeTab.value === 'library') {
    copyRef(card.refTag)
  } else if (activeTab.value === 'mcp') {
    activeMcpIdx.value = idx
  }
}

// Single computed pass per state update (avoids redundant per-binding object allocations)
const cardLayouts = computed(() =>
  SHOWCASE_CARDS.map((_, idx) => {
    if (activeTab.value === 'library') {
      return { x: idx * 192, y: 102, w: 176, h: 180, z: 2, compact: false, selected: false }
    }
    if (activeTab.value === 'canvas') {
      const p = canvasPos[idx] ?? { x: 24, y: 46, z: 2 }
      return { x: p.x, y: p.y, w: 196, h: 152, z: p.z, compact: false, selected: false }
    }
    if (idx === activeMcpIdx.value) {
      return { x: 0, y: 70, w: 212, h: 186, z: 4, compact: false, selected: true }
    }
    const otherIndices = [0, 1, 2].filter((i) => i !== activeMcpIdx.value)
    const slot = otherIndices.indexOf(idx)
    return { x: slot * 110, y: 268, w: 102, h: 44, z: 2, compact: true, selected: false }
  }),
)

const activeMcpCard = computed(() => SHOWCASE_CARDS[activeMcpIdx.value] ?? SHOWCASE_CARDS[0]!)
const currentTabMeta = computed(
  () => SHOWCASE_TABS.find((t) => t.id === activeTab.value) ?? SHOWCASE_TABS[0]!,
)
const showReset = computed(() => activeTab.value === 'canvas' && hasMovedCanvas.value)
</script>

<template>
  <section
    aria-label="Interactive Shared Pool preview"
    class="sp-auth-showcase relative flex h-full w-full flex-col justify-between overflow-hidden rounded-[24px] border border-[var(--border-hair)] bg-[var(--bg-surface)] p-7 xl:p-9"
  >
    <div aria-hidden="true" class="sp-auth-dots pointer-events-none absolute inset-0 opacity-70" />

    <!-- Top bar: sliding pill tablist + subtle Canvas reset -->
    <div class="relative z-10 flex items-center justify-between gap-3">
      <div
        ref="tablistRef"
        role="tablist"
        aria-label="Preview modes"
        class="relative inline-flex items-center rounded-full border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-1"
      >
        <span
          aria-hidden="true"
          class="sp-tab-slider sp-active-pill pointer-events-none absolute top-1 bottom-1 left-0 rounded-full"
          :style="{
            transform: `translate3d(${indicator.x}px, 0, 0)`,
            width: `${indicator.width}px`,
            opacity: indicator.ready ? 1 : 0,
          }"
        />

        <button
          v-for="(tab, idx) in SHOWCASE_TABS"
          :id="`showcase-tab-${tab.id}`"
          :key="tab.id"
          ref="tabButtons"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :tabindex="activeTab === tab.id ? 0 : -1"
          class="relative z-10 inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full px-3 text-[12.5px] font-medium transition-colors duration-200"
          :class="
            activeTab === tab.id
              ? indicator.ready
                ? 'text-[var(--fg-inverse)]'
                : 'sp-active-pill'
              : 'text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]'
          "
          @click="selectTab(tab.id)"
          @keydown="onTabKeydown($event, idx)"
        >
          <SolarListLinear v-if="tab.id === 'library'" class="size-3.5" aria-hidden="true" />
          <SolarGridLinear v-else-if="tab.id === 'canvas'" class="size-3.5" aria-hidden="true" />
          <SolarCodeLinear v-else class="size-3.5" aria-hidden="true" />
          <span>{{ tab.label }}</span>
        </button>
      </div>

      <button
        type="button"
        :disabled="!showReset"
        :aria-hidden="!showReset"
        :tabindex="showReset ? 0 : -1"
        class="pressable inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--border-hair)] bg-[var(--bg-canvas)] px-2.5 text-[11.5px] font-medium text-[var(--fg-secondary)] transition-opacity duration-200 hover:text-[var(--fg-primary)]"
        :class="showReset ? 'opacity-100' : 'pointer-events-none opacity-0'"
        @click="resetCanvas"
      >
        <SolarRestartLinear class="size-3" aria-hidden="true" />
        <span>Reset</span>
      </button>
    </div>

    <!-- Center shared-element morph stage (non-shrinking fixed coordinate space scaled smoothly) -->
    <div ref="stageWrapRef" class="relative z-10 my-auto flex w-full justify-center py-4">
      <div
        class="relative"
        :style="{
          width: `${Math.round(STAGE_W * stageScale)}px`,
          height: `${Math.round(STAGE_H * stageScale)}px`,
        }"
      >
        <div
          role="tabpanel"
          :aria-labelledby="`showcase-tab-${activeTab}`"
          class="absolute top-0 left-0 origin-top-left select-none"
          :style="{
            width: `${STAGE_W}px`,
            height: `${STAGE_H}px`,
            transform: stageScale < 1 ? `scale(${stageScale})` : undefined,
          }"
        >
          <!-- Canvas-only clean spatial section frame -->
          <div
            aria-hidden="true"
            class="sp-stage-layer pointer-events-none absolute inset-0 rounded-2xl border border-dashed border-[var(--border-strong)]/65 bg-[var(--bg-canvas)]/35"
            :class="activeTab === 'canvas' ? 'scale-100 opacity-100' : 'scale-[0.97] opacity-0'"
          >
            <span
              class="absolute top-3 left-3.5 font-mono text-[11px] font-medium tracking-tight text-[var(--fg-muted)]"
            >
              Desktop Design
            </span>
          </div>

          <ShowcaseMcpPanel :card="activeMcpCard" :visible="activeTab === 'mcp'" />

          <!-- The 3 persistent morphing reference cards -->
          <button
            v-for="(card, idx) in SHOWCASE_CARDS"
            :key="card.id"
            type="button"
            class="sp-morph-card sp-card-surface group absolute top-0 left-0 flex flex-col overflow-hidden rounded-2xl border text-left"
            :class="[
              draggingIdx === idx
                ? 'sp-morph-dragging cursor-grabbing shadow-[var(--shadow-overlay)]'
                : '',
              activeTab === 'canvas' ? 'touch-none' : 'cursor-pointer',
              activeTab === 'canvas' && draggingIdx !== idx ? 'cursor-grab' : '',
              cardLayouts[idx]!.selected
                ? 'border-[var(--border-strong)]'
                : 'border-[var(--border-hair)] hover:border-[var(--border-strong)]',
            ]"
            :style="{
              transform: `translate3d(${cardLayouts[idx]!.x}px, ${cardLayouts[idx]!.y}px, 0)`,
              width: `${cardLayouts[idx]!.w}px`,
              height: `${cardLayouts[idx]!.h}px`,
              zIndex: cardLayouts[idx]!.z,
            }"
            :aria-label="
              activeTab === 'library'
                ? `Copy ${card.refTag}`
                : activeTab === 'mcp'
                  ? `Inspect ${card.title}`
                  : `${card.title} canvas card`
            "
            @click="onCardClick(idx)"
            @pointerdown="onCardPointerDown($event, idx)"
            @pointermove="onCardPointerMove($event, idx)"
            @pointerup="onCardPointerUp($event, idx)"
            @pointercancel="onCardPointerUp($event, idx)"
          >
            <div
              aria-hidden="true"
              class="sp-art-wrap relative flex w-full items-center justify-center overflow-hidden bg-[var(--bg-subtle)]"
              :class="
                cardLayouts[idx]!.compact
                  ? 'h-0 flex-none p-0 opacity-0'
                  : 'min-h-0 flex-1 p-2 opacity-100'
              "
            >
              <ShowcaseCardArt :art="card.art" />
            </div>

            <div
              class="flex flex-col justify-center px-2.5"
              :class="cardLayouts[idx]!.compact ? 'h-full' : 'py-2'"
            >
              <div class="flex items-center justify-between gap-1.5">
                <span class="truncate text-[12px] font-medium text-[var(--fg-primary)]">
                  {{ card.title }}
                </span>

                <span
                  v-if="!cardLayouts[idx]!.compact"
                  class="inline-flex shrink-0 items-center gap-1 font-mono text-[10px] text-[var(--fg-muted)] transition-colors group-hover:text-[var(--fg-primary)]"
                >
                  <template v-if="activeTab === 'library'">
                    <SolarCheckCircleLinear
                      v-if="copiedRef === card.refTag"
                      class="size-3 text-[var(--fg-primary)]"
                      aria-hidden="true"
                    />
                    <SolarCopyLinear v-else class="size-2.5 opacity-70" aria-hidden="true" />
                    <span>{{ copiedRef === card.refTag ? 'Copied' : card.shortRef }}</span>
                  </template>
                  <span v-else>{{ card.shortRef }}</span>
                </span>
              </div>

              <div
                class="sp-tags-row flex items-center gap-1 overflow-hidden"
                :class="
                  activeTab === 'library' ? 'mt-1.5 max-h-6 opacity-100' : 'mt-0 max-h-0 opacity-0'
                "
                :aria-hidden="activeTab !== 'library'"
              >
                <span
                  v-for="tag in card.tags.slice(0, 2)"
                  :key="tag"
                  class="truncate rounded-full bg-[var(--bg-subtle)] px-1.5 py-0.5 font-mono text-[9.5px] text-[var(--fg-muted)]"
                >
                  #{{ tag }}
                </span>
              </div>
            </div>
          </button>
        </div>
      </div>
    </div>

    <div class="relative z-10 min-h-[52px] max-w-[380px]">
      <Transition name="sp-caption" mode="out-in">
        <h2
          :key="currentTabMeta.id"
          class="text-[21px] leading-[1.24] font-semibold tracking-tight text-balance text-[var(--fg-primary)]"
        >
          {{ currentTabMeta.headline }}
        </h2>
      </Transition>
    </div>
  </section>
</template>

<style scoped>
.sp-auth-dots {
  background-image: radial-gradient(var(--border-strong) 1px, transparent 1px);
  background-size: 20px 20px;
}

.sp-tab-slider {
  @media (prefers-reduced-motion: no-preference) {
    transition:
      transform 280ms var(--ease-out),
      width 280ms var(--ease-out),
      opacity 160ms ease;
  }
}

.sp-morph-card {
  will-change: transform, width, height;

  @media (prefers-reduced-motion: no-preference) {
    transition:
      transform 460ms var(--ease-out),
      width 460ms var(--ease-out),
      height 460ms var(--ease-out),
      border-color 180ms ease,
      box-shadow 220ms var(--ease-out);
  }
}

.sp-morph-dragging {
  transition: box-shadow 140ms ease !important;
}

.sp-stage-layer {
  @media (prefers-reduced-motion: no-preference) {
    transition:
      opacity 260ms var(--ease-out),
      transform 320ms var(--ease-out);
  }
}

.sp-art-wrap {
  @media (prefers-reduced-motion: no-preference) {
    transition:
      opacity 220ms var(--ease-out),
      padding 280ms var(--ease-out);
  }
}

.sp-tags-row {
  @media (prefers-reduced-motion: no-preference) {
    transition:
      max-height 260ms var(--ease-out),
      opacity 200ms var(--ease-out),
      margin-top 260ms var(--ease-out);
  }
}

.sp-caption-enter-active,
.sp-caption-leave-active {
  transition: opacity 150ms var(--ease-out);

  @media (prefers-reduced-motion: no-preference) {
    transition:
      opacity 180ms var(--ease-out),
      transform 220ms var(--ease-out);
  }
}

.sp-caption-enter-from {
  opacity: 0;

  @media (prefers-reduced-motion: no-preference) {
    transform: translateY(4px);
  }
}

.sp-caption-leave-to {
  opacity: 0;

  @media (prefers-reduced-motion: no-preference) {
    transform: translateY(-4px);
  }
}
</style>
