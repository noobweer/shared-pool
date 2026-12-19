<script setup lang="ts">
import { useClipboard, useElementSize } from '@vueuse/core'
import { computed, nextTick, onMounted, reactive, ref, watch } from 'vue'
import SolarCheckCircleLinear from '~icons/solar/check-circle-linear'
import SolarCodeLinear from '~icons/solar/code-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarListLinear from '~icons/solar/list-linear'
import SolarRestartLinear from '~icons/solar/restart-linear'
import SolarGridLinear from '~icons/solar/widget-4-linear'

type DemoTab = 'library' | 'canvas' | 'mcp'

interface ShowcaseCard {
  id: string
  refTag: string
  shortRef: string
  title: string
  tags: string[]
  meta: string
  art: 'dither' | 'wave' | 'brush'
}

const CARDS: ShowcaseCard[] = [
  {
    id: 'split-auth',
    refTag: 'pool:nppsha',
    shortRef: 'nppsha',
    title: 'Split Auth',
    tags: ['auth', 'minimal', 'split-screen'],
    meta: 'Monochrome split sign-in · webp',
    art: 'dither',
  },
  {
    id: 'voice-aura',
    refTag: 'pool:777vzs',
    shortRef: '777vzs',
    title: 'Voice Aura',
    tags: ['auth', 'signup', 'halftone'],
    meta: 'Framed showcase card · webp',
    art: 'wave',
  },
  {
    id: 'type-grid',
    refTag: 'pool:4k9m2a',
    shortRef: '4k9m2a',
    title: 'Type Grid',
    tags: ['canvas', 'minimal', 'sketch'],
    meta: 'Spatial canvas notes · webp',
    art: 'brush',
  },
]

const TABS: { id: DemoTab; label: string; headline: string }[] = [
  {
    id: 'library',
    label: 'Library',
    headline: 'Save once. Find any visual reference fast.',
  },
  {
    id: 'canvas',
    label: 'Canvas',
    headline: 'Arrange freely on a quiet spatial board.',
  },
  {
    id: 'mcp',
    label: 'MCP',
    headline: 'Hand pool tags straight to your AI agent.',
  },
]

const STAGE_W = 560
const STAGE_H = 384

const activeTab = ref<DemoTab>('library')
const activeMcpIdx = ref(0)
const stageWrapRef = ref<HTMLElement | null>(null)
const { width: wrapWidth } = useElementSize(stageWrapRef)
const stageScale = computed(() => {
  if (!wrapWidth.value || wrapWidth.value >= STAGE_W) return 1
  return Math.max(0.72, wrapWidth.value / STAGE_W)
})

const tabButtons = ref<HTMLButtonElement[]>([])
const indicator = reactive({ x: 0, width: 0, ready: false })

function syncIndicator() {
  const idx = TABS.findIndex((t) => t.id === activeTab.value)
  const btn = tabButtons.value[idx]
  if (!btn) return
  indicator.x = btn.offsetLeft
  indicator.width = btn.offsetWidth
  indicator.ready = true
}

onMounted(() => {
  nextTick(syncIndicator)
})

watch(activeTab, () => {
  nextTick(syncIndicator)
})

function selectTab(id: DemoTab) {
  activeTab.value = id
}

function onTabKeydown(e: KeyboardEvent, idx: number) {
  let nextIdx = idx
  if (e.key === 'ArrowRight') nextIdx = (idx + 1) % TABS.length
  else if (e.key === 'ArrowLeft') nextIdx = (idx - 1 + TABS.length) % TABS.length
  else if (e.key === 'Home') nextIdx = 0
  else if (e.key === 'End') nextIdx = TABS.length - 1
  else return
  e.preventDefault()
  const next = TABS[nextIdx]
  if (!next) return
  activeTab.value = next.id
  tabButtons.value[nextIdx]?.focus()
}

// Copy feedback on Library cards
const { copy } = useClipboard()
const copiedRef = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

async function copyRef(refTag: string) {
  await copy(refTag)
  copiedRef.value = refTag
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => {
    copiedRef.value = null
  }, 1400)
}

// Spacious Canvas coordinates (preserved across tab morphs)
const INITIAL_CANVAS_POS = [
  { x: 24, y: 46, z: 2 },
  { x: 340, y: 36, z: 3 },
  { x: 184, y: 212, z: 4 },
]

const canvasPos = reactive(INITIAL_CANVAS_POS.map((p) => ({ ...p })))
const draggingIdx = ref<number | null>(null)
const hasMovedCanvas = ref(false)
let zCounter = 5
let dragStartX = 0
let dragStartY = 0
let originX = 0
let originY = 0

function onCardPointerDown(e: PointerEvent, idx: number) {
  if (activeTab.value !== 'canvas' || e.button !== 0) return
  e.preventDefault()
  const el = e.currentTarget as HTMLElement | null
  el?.setPointerCapture(e.pointerId)
  draggingIdx.value = idx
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
    hasMovedCanvas.value = true
  }
}

function onCardPointerUp(e: PointerEvent, idx: number) {
  if (draggingIdx.value !== idx) return
  const el = e.currentTarget as HTMLElement | null
  if (el?.hasPointerCapture(e.pointerId)) {
    el.releasePointerCapture(e.pointerId)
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
  const card = CARDS[idx]
  if (!card) return
  if (activeTab.value === 'library') {
    copyRef(card.refTag)
  } else if (activeTab.value === 'mcp') {
    activeMcpIdx.value = idx
  }
}

// Consistent rectangular card proportions across all 3 modes
function cardLayout(idx: number) {
  if (activeTab.value === 'library') {
    return {
      x: idx * 192,
      y: 102,
      w: 176,
      h: 180,
      z: 2,
      compact: false,
      selected: false,
    }
  }

  if (activeTab.value === 'canvas') {
    const p = canvasPos[idx] ?? { x: 24, y: 46, z: 2 }
    return {
      x: p.x,
      y: p.y,
      w: 196,
      h: 152,
      z: p.z,
      compact: false,
      selected: false,
    }
  }

  // MCP mode: active card morphs into primary left reference; other two morph into compact tiles below
  if (idx === activeMcpIdx.value) {
    return {
      x: 0,
      y: 70,
      w: 212,
      h: 186,
      z: 4,
      compact: false,
      selected: true,
    }
  }
  const otherIndices = [0, 1, 2].filter((i) => i !== activeMcpIdx.value)
  const slot = otherIndices.indexOf(idx)
  return {
    x: slot * 110,
    y: 268,
    w: 102,
    h: 44,
    z: 2,
    compact: true,
    selected: false,
  }
}

const activeMcpCard = computed(() => CARDS[activeMcpIdx.value] ?? CARDS[0]!)
const currentTabMeta = computed(() => TABS.find((t) => t.id === activeTab.value) ?? TABS[0]!)
</script>

<template>
  <section
    aria-label="Interactive Shared Pool preview"
    class="sp-auth-showcase relative flex h-full w-full flex-col justify-between overflow-hidden rounded-[24px] border border-[var(--border-hair)] bg-[var(--bg-surface)] p-7 xl:p-9"
  >
    <!-- Quiet dot-grid backdrop -->
    <div aria-hidden="true" class="sp-auth-dots pointer-events-none absolute inset-0 opacity-70" />

    <!-- Top bar: sliding pill tablist + subtle Canvas reset -->
    <div class="relative z-10 flex items-center justify-between gap-3">
      <div
        role="tablist"
        aria-label="Preview modes"
        class="relative inline-flex items-center rounded-full border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-1"
      >
        <!-- Sliding active pill indicator -->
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
          v-for="(tab, idx) in TABS"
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
              ? 'text-[var(--fg-inverse)]'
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
        class="pressable inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full border border-[var(--border-hair)] bg-[var(--bg-canvas)] px-2.5 text-[11.5px] font-medium text-[var(--fg-secondary)] transition-opacity duration-200 hover:text-[var(--fg-primary)]"
        :class="
          activeTab === 'canvas' && hasMovedCanvas ? 'opacity-100' : 'pointer-events-none opacity-0'
        "
        :tabindex="activeTab === 'canvas' && hasMovedCanvas ? 0 : -1"
        @click="resetCanvas"
      >
        <SolarRestartLinear class="size-3" aria-hidden="true" />
        <span>Reset</span>
      </button>
    </div>

    <!-- Center shared-element morph stage (scales gracefully if narrower than 560px) -->
    <div
      ref="stageWrapRef"
      class="relative z-10 my-auto flex w-full items-center justify-center py-4"
    >
      <div
        class="relative flex items-center justify-center"
        :style="{
          width: `${Math.round(STAGE_W * stageScale)}px`,
          height: `${Math.round(STAGE_H * stageScale)}px`,
        }"
      >
        <div
          role="tabpanel"
          :aria-labelledby="`showcase-tab-${activeTab}`"
          class="relative origin-top-left select-none"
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

          <!-- MCP-only connector & concise agent card on the right -->
          <div
            class="sp-stage-layer absolute top-[70px] right-0 flex h-[242px] w-[312px] flex-col justify-between rounded-2xl border border-[var(--border-hair)] bg-[var(--bg-canvas)]/95 p-4.5 shadow-[var(--shadow-card)] backdrop-blur-sm"
            :class="
              activeTab === 'mcp'
                ? 'pointer-events-auto translate-x-0 opacity-100'
                : 'pointer-events-none translate-x-3 opacity-0'
            "
            :aria-hidden="activeTab !== 'mcp'"
          >
            <!-- Connector line bridging active card -> MCP panel -->
            <span
              aria-hidden="true"
              class="pointer-events-none absolute top-[92px] -left-9 h-px w-9 border-t border-dashed border-[var(--border-strong)]"
            />

            <div class="space-y-3.5">
              <div class="flex items-center justify-between gap-2">
                <span class="font-mono text-[11.5px] font-medium text-[var(--fg-primary)]">
                  get_item("{{ activeMcpCard.refTag }}")
                </span>
                <span class="size-1.5 rounded-full bg-[var(--fg-primary)]/70" aria-hidden="true" />
              </div>

              <div class="space-y-1">
                <p class="text-[14.5px] font-semibold tracking-tight text-[var(--fg-primary)]">
                  {{ activeMcpCard.title }}
                </p>
                <p class="text-[12px] text-[var(--fg-secondary)]">
                  {{ activeMcpCard.meta }}
                </p>
              </div>

              <div class="flex flex-wrap gap-1.5 pt-0.5">
                <span
                  v-for="tag in activeMcpCard.tags"
                  :key="tag"
                  class="rounded-full bg-[var(--bg-subtle)] px-2.5 py-0.5 font-mono text-[10.5px] text-[var(--fg-secondary)]"
                >
                  #{{ tag }}
                </span>
              </div>
            </div>

            <div
              class="flex items-center justify-between border-t border-[var(--border-hair)] pt-3 font-mono text-[10.5px] text-[var(--fg-muted)]"
            >
              <span>Streamable HTTP</span>
              <span>200 OK</span>
            </div>
          </div>

          <!-- The 3 persistent morphing reference cards -->
          <button
            v-for="(card, idx) in CARDS"
            :key="card.id"
            type="button"
            class="sp-morph-card sp-card-surface group absolute top-0 left-0 flex flex-col overflow-hidden rounded-2xl border text-left"
            :class="[
              draggingIdx === idx
                ? 'sp-morph-dragging cursor-grabbing shadow-[var(--shadow-overlay)]'
                : '',
              activeTab === 'canvas' && draggingIdx !== idx ? 'cursor-grab' : '',
              activeTab !== 'canvas' ? 'cursor-pointer' : '',
              cardLayout(idx).selected
                ? 'border-[var(--border-strong)]'
                : 'border-[var(--border-hair)] hover:border-[var(--border-strong)]',
            ]"
            :style="{
              transform: `translate3d(${cardLayout(idx).x}px, ${cardLayout(idx).y}px, 0)`,
              width: `${cardLayout(idx).w}px`,
              height: `${cardLayout(idx).h}px`,
              zIndex: cardLayout(idx).z,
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
            <!-- Visual artwork area: consistent rectangular proportion across Library, Canvas, MCP -->
            <div
              class="sp-art-wrap relative flex w-full items-center justify-center overflow-hidden bg-[var(--bg-subtle)]"
              :class="
                cardLayout(idx).compact
                  ? 'h-0 flex-none p-0 opacity-0'
                  : 'min-h-0 flex-1 p-2 opacity-100'
              "
              :aria-hidden="cardLayout(idx).compact"
            >
              <!-- Art 1: Split Auth (monochrome split form + dithered landscape) -->
              <div
                v-if="card.art === 'dither'"
                class="grid h-full w-full grid-cols-2 overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)]"
              >
                <div class="flex flex-col justify-center gap-1.5 px-2.5">
                  <span class="h-1.5 w-7 rounded-full bg-[var(--fg-primary)]/75" />
                  <span class="h-2 w-full rounded bg-[var(--bg-subtle)]" />
                  <span class="h-2.5 w-full rounded bg-[var(--fg-primary)]/85" />
                </div>
                <svg
                  class="h-full w-full"
                  viewBox="0 0 96 104"
                  preserveAspectRatio="xMidYMid slice"
                >
                  <defs>
                    <pattern id="sp-dither" width="4" height="4" patternUnits="userSpaceOnUse">
                      <rect width="1.5" height="1.5" fill="currentColor" opacity="0.28" />
                      <rect
                        x="2"
                        y="2"
                        width="1.5"
                        height="1.5"
                        fill="currentColor"
                        opacity="0.18"
                      />
                    </pattern>
                  </defs>
                  <rect
                    width="96"
                    height="104"
                    fill="url(#sp-dither)"
                    class="text-[var(--fg-primary)]"
                  />
                  <circle
                    cx="68"
                    cy="24"
                    r="9"
                    fill="currentColor"
                    class="text-[var(--fg-primary)]/18"
                  />
                  <path
                    d="M0 72 Q28 46 56 64 T96 54 L96 104 L0 104 Z"
                    fill="currentColor"
                    class="text-[var(--fg-primary)]/28"
                  />
                  <path
                    d="M0 84 Q38 66 72 80 T96 74 L96 104 L0 104 Z"
                    fill="currentColor"
                    class="text-[var(--fg-primary)]/50"
                  />
                </svg>
              </div>

              <!-- Art 2: Voice Aura (halftone soundwave + floating pill card) -->
              <div
                v-else-if="card.art === 'wave'"
                class="relative flex h-full w-full items-center justify-center overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-2"
              >
                <svg
                  class="h-full w-full text-[var(--fg-primary)]/22"
                  viewBox="0 0 120 76"
                  fill="currentColor"
                  aria-hidden="true"
                >
                  <rect x="10" y="28" width="4" height="20" rx="2" />
                  <rect x="20" y="20" width="4" height="36" rx="2" />
                  <rect x="30" y="12" width="4" height="52" rx="2" />
                  <rect x="40" y="18" width="4" height="40" rx="2" />
                  <rect x="50" y="8" width="4" height="60" rx="2" />
                  <rect x="60" y="14" width="4" height="48" rx="2" />
                  <rect x="70" y="10" width="4" height="56" rx="2" />
                  <rect x="80" y="20" width="4" height="36" rx="2" />
                  <rect x="90" y="16" width="4" height="44" rx="2" />
                  <rect x="100" y="26" width="4" height="24" rx="2" />
                </svg>
                <div
                  class="absolute flex items-center gap-1.5 rounded-lg border border-[var(--border-strong)]/60 bg-[var(--bg-surface)] px-2.5 py-1.5 shadow-sm"
                >
                  <span class="size-1.5 rounded-full bg-[var(--focus-ring)]" />
                  <span class="h-1.5 w-10 rounded-full bg-[var(--fg-primary)]/70" />
                </div>
              </div>

              <!-- Art 3: Type Grid (clean typographic poster + bezier curve) -->
              <div
                v-else
                class="relative flex h-full w-full flex-col justify-between overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-2.5"
              >
                <span
                  class="font-mono text-[17px] leading-none font-semibold tracking-tight text-[var(--fg-primary)]/80"
                >
                  Aa
                </span>
                <svg
                  class="h-8 w-full text-[var(--fg-primary)]"
                  viewBox="0 0 120 34"
                  fill="none"
                  aria-hidden="true"
                >
                  <path
                    d="M6 26 C 34 4, 68 30, 114 8"
                    stroke="currentColor"
                    stroke-opacity="0.55"
                    stroke-width="2"
                    stroke-linecap="round"
                  />
                  <circle cx="6" cy="26" r="2.5" fill="currentColor" fill-opacity="0.7" />
                  <circle cx="114" cy="8" r="2.5" fill="currentColor" fill-opacity="0.7" />
                </svg>
              </div>
            </div>

            <!-- Card footer: title + short ref, plus subtle tags row in Library -->
            <div
              class="flex flex-col justify-center px-2.5"
              :class="cardLayout(idx).compact ? 'h-full' : 'py-2'"
            >
              <div class="flex items-center justify-between gap-1.5">
                <span class="truncate text-[12px] font-medium text-[var(--fg-primary)]">
                  {{ card.title }}
                </span>

                <span
                  v-if="!cardLayout(idx).compact"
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

              <!-- Library-only concise tag row (smoothly collapses during morph to Canvas/MCP) -->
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

    <!-- Bottom editorial caption: concise, dynamic per tab -->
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
