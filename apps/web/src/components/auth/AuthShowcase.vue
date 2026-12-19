<script setup lang="ts">
import { useClipboard } from '@vueuse/core'
import { computed, reactive, ref } from 'vue'
import SolarCheckCircleLinear from '~icons/solar/check-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarListLinear from '~icons/solar/list-linear'
import SolarRestartLinear from '~icons/solar/restart-linear'
import SolarCodeLinear from '~icons/solar/code-linear'
import SolarGridLinear from '~icons/solar/widget-4-linear'

type DemoTab = 'library' | 'canvas' | 'mcp'

interface DemoCard {
  id: string
  refTag: string
  title: string
  domain: string
  space: string
  tags: string[]
  summary: string
  preview: 'split-auth' | 'tokens' | 'canvas-flow'
}

const DEMO_CARDS: DemoCard[] = [
  {
    id: 'auth',
    refTag: 'pool:nppsha',
    title: 'Split-Screen Auth Layout',
    domain: 'pinterest.com',
    space: 'Desktop Design',
    tags: ['auth', 'split-screen', 'minimal'],
    summary:
      'Calm two-column sign-in screen pairing a borderless form with a monochrome visual stage.',
    preview: 'split-auth',
  },
  {
    id: 'tokens',
    refTag: 'pool:777vzs',
    title: 'Product Showcase Sign-Up',
    domain: 'pinterest.com',
    space: 'Desktop Design',
    tags: ['auth', 'signup', 'minimal'],
    summary:
      'Framed halftone showcase panel with an interactive widget preview and editorial footer.',
    preview: 'tokens',
  },
  {
    id: 'spatial',
    refTag: 'pool:4k9m2a',
    title: 'Spatial Reference Canvas',
    domain: 'pond.raphaelsalaja.com',
    space: 'References',
    tags: ['canvas', 'minimal'],
    summary:
      'Infinite dot-grid board for grouping screenshots, notes, and sketches into spatial sections.',
    preview: 'canvas-flow',
  },
]

const TABS: { id: DemoTab; label: string }[] = [
  { id: 'library', label: 'Library' },
  { id: 'canvas', label: 'Canvas' },
  { id: 'mcp', label: 'MCP' },
]

const activeTab = ref<DemoTab>('library')
const tabButtons = ref<HTMLButtonElement[]>([])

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

// Library demo state
const activeTag = ref<string>('all')
const FILTER_TAGS = ['all', 'auth', 'minimal', 'canvas'] as const

const filteredCards = computed(() => {
  if (activeTag.value === 'all') return DEMO_CARDS
  return DEMO_CARDS.filter((c) => c.tags.includes(activeTag.value))
})

const { copy } = useClipboard()
const copiedRef = ref<string | null>(null)
let copiedTimer: ReturnType<typeof setTimeout> | null = null

async function copyRef(refTag: string) {
  await copy(refTag)
  copiedRef.value = refTag
  if (copiedTimer) clearTimeout(copiedTimer)
  copiedTimer = setTimeout(() => {
    copiedRef.value = null
  }, 1500)
}

// Canvas demo state (draggable mini cards inside bounded stage)
interface CanvasNode {
  id: string
  refTag: string
  title: string
  tag: string
  x: number
  y: number
  z: number
  preview: DemoCard['preview']
}

const INITIAL_NODES: CanvasNode[] = [
  {
    id: 'n1',
    refTag: 'pool:nppsha',
    title: 'Split-Screen Auth',
    tag: 'auth',
    x: 24,
    y: 44,
    z: 1,
    preview: 'split-auth',
  },
  {
    id: 'n2',
    refTag: 'pool:777vzs',
    title: 'Showcase Sign-Up',
    tag: 'signup',
    x: 214,
    y: 66,
    z: 2,
    preview: 'tokens',
  },
  {
    id: 'n3',
    refTag: 'pool:4k9m2a',
    title: 'Spatial Canvas',
    tag: 'canvas',
    x: 108,
    y: 164,
    z: 3,
    preview: 'canvas-flow',
  },
]

const canvasStageRef = ref<HTMLElement | null>(null)
const nodes = reactive<CanvasNode[]>(INITIAL_NODES.map((n) => ({ ...n })))
const draggingId = ref<string | null>(null)
const hasMovedCanvas = ref(false)
let zCounter = 4
let dragStartX = 0
let dragStartY = 0
let nodeOriginX = 0
let nodeOriginY = 0

function onNodePointerDown(e: PointerEvent, node: CanvasNode) {
  if (e.button !== 0) return
  e.preventDefault()
  const el = e.currentTarget as HTMLElement | null
  el?.setPointerCapture(e.pointerId)
  draggingId.value = node.id
  zCounter += 1
  node.z = zCounter
  dragStartX = e.clientX
  dragStartY = e.clientY
  nodeOriginX = node.x
  nodeOriginY = node.y
}

function onNodePointerMove(e: PointerEvent, node: CanvasNode) {
  if (draggingId.value !== node.id) return
  const stage = canvasStageRef.value
  const dx = e.clientX - dragStartX
  const dy = e.clientY - dragStartY
  const maxX = stage ? Math.max(16, stage.clientWidth - 188) : 260
  const maxY = stage ? Math.max(36, stage.clientHeight - 122) : 180
  node.x = Math.min(Math.max(12, Math.round(nodeOriginX + dx)), maxX)
  node.y = Math.min(Math.max(36, Math.round(nodeOriginY + dy)), maxY)
  if (Math.abs(dx) > 4 || Math.abs(dy) > 4) {
    hasMovedCanvas.value = true
  }
}

function onNodePointerUp(e: PointerEvent, node: CanvasNode) {
  if (draggingId.value !== node.id) return
  const el = e.currentTarget as HTMLElement | null
  if (el?.hasPointerCapture(e.pointerId)) {
    el.releasePointerCapture(e.pointerId)
  }
  draggingId.value = null
}

function resetCanvas() {
  INITIAL_NODES.forEach((init, i) => {
    const target = nodes[i]
    if (!target) return
    target.x = init.x
    target.y = init.y
    target.z = init.z
  })
  hasMovedCanvas.value = false
}

// MCP demo state
const selectedMcpId = ref<string>('auth')
const activeMcpItem = computed(
  () => DEMO_CARDS.find((c) => c.id === selectedMcpId.value) ?? DEMO_CARDS[0]!,
)
</script>

<template>
  <section
    aria-label="Interactive Shared Pool preview"
    class="sp-auth-showcase relative flex h-full w-full flex-col justify-between overflow-hidden rounded-[24px] border border-[var(--border-hair)] bg-[var(--bg-surface)] p-7 xl:p-9"
  >
    <!-- Subtle dot-grid backdrop echoing SpaceCanvas -->
    <div aria-hidden="true" class="sp-auth-dots pointer-events-none absolute inset-0 opacity-75" />

    <!-- Top bar: mode switcher + transport note -->
    <div class="relative z-10 flex flex-wrap items-center justify-between gap-3">
      <div
        role="tablist"
        aria-label="Preview modes"
        class="inline-flex items-center gap-0.5 rounded-full border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-1"
      >
        <button
          v-for="(tab, idx) in TABS"
          :id="`showcase-tab-${tab.id}`"
          :key="tab.id"
          ref="tabButtons"
          type="button"
          role="tab"
          :aria-selected="activeTab === tab.id"
          :tabindex="activeTab === tab.id ? 0 : -1"
          class="pressable inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-full px-3 text-[12.5px] font-medium transition-colors"
          :class="
            activeTab === tab.id
              ? 'sp-active-pill border border-transparent'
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

      <span class="font-mono text-[11px] tracking-tight text-[var(--fg-muted)]">
        self-hosted · mcp ready
      </span>
    </div>

    <!-- Center interactive micro-demo stage (fixed min-height prevents layout jump across tabs) -->
    <div class="relative z-10 my-auto py-6">
      <div
        class="mx-auto w-full max-w-[520px] rounded-2xl border border-[var(--border-hair)] bg-[var(--bg-canvas)]/90 p-4 shadow-[var(--shadow-card)] backdrop-blur-sm"
      >
        <!-- TAB 1: Library -->
        <div
          v-show="activeTab === 'library'"
          role="tabpanel"
          aria-labelledby="showcase-tab-library"
          class="min-h-[304px]"
        >
          <div class="mb-3.5 flex items-center justify-between gap-2">
            <div class="flex flex-wrap items-center gap-1.5">
              <button
                v-for="tag in FILTER_TAGS"
                :key="tag"
                type="button"
                class="pressable cursor-pointer rounded-full px-2.5 py-1 text-[11.5px] font-medium transition-colors"
                :class="
                  activeTag === tag
                    ? 'sp-active-pill'
                    : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
                "
                @click="activeTag = tag"
              >
                {{ tag === 'all' ? 'All' : `#${tag}` }}
              </button>
            </div>
            <span class="font-mono text-[11px] text-[var(--fg-muted)] tabular-nums">
              {{ filteredCards.length }} saved
            </span>
          </div>

          <div class="grid grid-cols-1 gap-2.5 sm:grid-cols-2">
            <article
              v-for="card in filteredCards"
              :key="card.id"
              class="sp-card-surface group flex flex-col justify-between rounded-xl border border-[var(--border-hair)] p-2.5"
              :class="filteredCards.length === 3 && card.id === 'spatial' ? 'sm:col-span-2' : ''"
            >
              <!-- Crisp abstract wireframe preview -->
              <div
                class="mb-2.5 flex h-[76px] w-full items-center justify-center overflow-hidden rounded-lg bg-[var(--bg-subtle)] p-2.5"
              >
                <div
                  v-if="card.preview === 'split-auth'"
                  class="grid h-full w-full grid-cols-2 gap-1.5 rounded-md border border-[var(--border-hair)] bg-[var(--bg-surface)] p-1.5"
                >
                  <div class="flex flex-col justify-center gap-1 px-1">
                    <div class="h-1.5 w-8 rounded-full bg-[var(--fg-primary)]/70" />
                    <div class="h-2.5 w-full rounded bg-[var(--bg-subtle)]" />
                    <div class="h-2.5 w-full rounded bg-[var(--fg-primary)]/80" />
                  </div>
                  <div class="sp-auth-dots rounded bg-[var(--bg-subtle)]" />
                </div>

                <div
                  v-else-if="card.preview === 'tokens'"
                  class="flex h-full w-full items-center gap-2 rounded-md border border-[var(--border-hair)] bg-[var(--bg-surface)] p-2"
                >
                  <div
                    class="flex h-full w-1/2 flex-col justify-between rounded bg-[var(--bg-subtle)] p-1.5"
                  >
                    <div class="flex gap-1">
                      <span class="h-1.5 w-5 rounded-full bg-[var(--fg-primary)]/60" />
                      <span class="h-1.5 w-3 rounded-full bg-[var(--fg-muted)]/40" />
                    </div>
                    <div class="h-2 w-10 rounded-full bg-[var(--fg-primary)]/75" />
                  </div>
                  <div class="flex flex-1 flex-col gap-1">
                    <div class="h-2 w-full rounded bg-[var(--bg-subtle)]" />
                    <div class="h-2 w-4/5 rounded bg-[var(--bg-subtle)]" />
                    <div class="mt-0.5 h-2.5 w-full rounded bg-[var(--fg-primary)]/80" />
                  </div>
                </div>

                <div
                  v-else
                  class="sp-auth-dots relative flex h-full w-full items-center justify-between gap-2 rounded-md border border-[var(--border-hair)] bg-[var(--bg-surface)] px-3 py-2"
                >
                  <div
                    class="h-10 w-16 rounded border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-1.5"
                  >
                    <div class="h-4 w-full rounded-sm bg-[var(--bg-subtle)]" />
                    <div class="mt-1 h-1 w-8 rounded-full bg-[var(--fg-muted)]/50" />
                  </div>
                  <div
                    class="h-11 w-20 rounded border border-[var(--border-strong)] bg-[var(--bg-canvas)] p-1.5"
                  >
                    <div class="h-5 w-full rounded-sm bg-[var(--bg-subtle)]" />
                    <div class="mt-1 h-1 w-10 rounded-full bg-[var(--fg-primary)]/60" />
                  </div>
                  <div
                    class="h-9 w-16 rounded border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-1.5"
                  >
                    <div class="h-3.5 w-full rounded-sm bg-[var(--bg-subtle)]" />
                    <div class="mt-1 h-1 w-7 rounded-full bg-[var(--fg-muted)]/50" />
                  </div>
                </div>
              </div>

              <div class="space-y-1.5">
                <p class="truncate text-[12.5px] font-medium text-[var(--fg-primary)]">
                  {{ card.title }}
                </p>

                <div class="flex items-center justify-between gap-2">
                  <p class="truncate text-[11px] text-[var(--fg-muted)]">
                    {{ card.domain }}
                  </p>

                  <button
                    type="button"
                    class="pressable inline-flex h-6 shrink-0 cursor-pointer items-center gap-1 rounded-md bg-[var(--bg-subtle)] px-1.5 font-mono text-[10.5px] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
                    :aria-label="`Copy ${card.refTag}`"
                    @click="copyRef(card.refTag)"
                  >
                    <SolarCheckCircleLinear
                      v-if="copiedRef === card.refTag"
                      class="size-3 text-[var(--fg-primary)]"
                      aria-hidden="true"
                    />
                    <SolarCopyLinear v-else class="size-3" aria-hidden="true" />
                    <span>{{ copiedRef === card.refTag ? 'Copied' : card.refTag }}</span>
                  </button>
                </div>
              </div>
            </article>
          </div>
        </div>

        <!-- TAB 2: Interactive Draggable Mini Canvas -->
        <div
          v-show="activeTab === 'canvas'"
          role="tabpanel"
          aria-labelledby="showcase-tab-canvas"
          class="min-h-[304px]"
        >
          <div class="mb-2.5 flex items-center justify-between gap-2">
            <span class="text-[12px] font-medium text-[var(--fg-secondary)]">
              {{ hasMovedCanvas ? 'Desktop Design · Arranged' : 'Drag cards to arrange' }}
            </span>
            <button
              v-if="hasMovedCanvas"
              type="button"
              class="pressable inline-flex h-6 cursor-pointer items-center gap-1 rounded-md bg-[var(--bg-subtle)] px-2 text-[11px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
              @click="resetCanvas"
            >
              <SolarRestartLinear class="size-3" aria-hidden="true" />
              Reset
            </button>
            <span v-else class="font-mono text-[11px] text-[var(--fg-muted)]">
              100% · 3 items
            </span>
          </div>

          <div
            ref="canvasStageRef"
            class="sp-auth-dots relative h-[268px] w-full overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-surface)] select-none"
          >
            <!-- Subtle section container -->
            <div
              class="pointer-events-none absolute top-3 left-3 rounded-lg border border-dashed border-[var(--border-strong)]/60 px-2.5 py-1"
            >
              <span class="font-mono text-[10.5px] font-medium text-[var(--fg-muted)]">
                Auth References
              </span>
            </div>

            <div
              v-for="node in nodes"
              :key="node.id"
              class="sp-card-surface absolute top-0 left-0 w-[172px] touch-none rounded-xl border p-2 transition-shadow"
              :class="
                draggingId === node.id
                  ? 'cursor-grabbing border-[var(--border-strong)] shadow-[var(--shadow-overlay)]'
                  : 'cursor-grab border-[var(--border-hair)]'
              "
              :style="{
                transform: `translate3d(${node.x}px, ${node.y}px, 0)`,
                zIndex: node.z,
              }"
              @pointerdown="onNodePointerDown($event, node)"
              @pointermove="onNodePointerMove($event, node)"
              @pointerup="onNodePointerUp($event, node)"
              @pointercancel="onNodePointerUp($event, node)"
            >
              <div
                class="mb-1.5 flex h-11 items-center gap-1.5 rounded-md bg-[var(--bg-subtle)] p-1.5"
              >
                <div class="h-full w-1/2 rounded-sm bg-[var(--bg-canvas)]/90" />
                <div class="flex flex-1 flex-col gap-1">
                  <div class="h-1.5 w-full rounded-full bg-[var(--fg-primary)]/45" />
                  <div class="h-1.5 w-2/3 rounded-full bg-[var(--fg-muted)]/35" />
                </div>
              </div>
              <p class="truncate text-[11.5px] font-medium text-[var(--fg-primary)]">
                {{ node.title }}
              </p>
              <div
                class="mt-0.5 flex items-center justify-between text-[10px] text-[var(--fg-muted)]"
              >
                <span class="font-mono">{{ node.refTag }}</span>
                <span>#{{ node.tag }}</span>
              </div>
            </div>
          </div>
        </div>

        <!-- TAB 3: Interactive MCP Inspector -->
        <div
          v-show="activeTab === 'mcp'"
          role="tabpanel"
          aria-labelledby="showcase-tab-mcp"
          class="min-h-[304px]"
        >
          <div class="mb-3 flex items-center justify-between gap-2">
            <span class="text-[12px] text-[var(--fg-secondary)]">Pick a reference tag</span>
            <div class="flex items-center gap-1.5">
              <button
                v-for="card in DEMO_CARDS.slice(0, 2)"
                :key="card.id"
                type="button"
                class="pressable cursor-pointer rounded-md px-2 py-1 font-mono text-[11px] font-medium transition-colors"
                :class="
                  selectedMcpId === card.id
                    ? 'sp-active-pill'
                    : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
                "
                @click="selectedMcpId = card.id"
              >
                {{ card.refTag }}
              </button>
            </div>
          </div>

          <div class="space-y-2.5">
            <!-- Prompt chip -->
            <div
              class="rounded-xl border border-[var(--border-hair)] bg-[var(--bg-surface)] px-3.5 py-2.5 text-[12.5px] text-[var(--fg-primary)]"
            >
              <span class="mr-2 font-mono text-[11px] text-[var(--fg-muted)]">prompt</span>
              Redesign the sign-in flow inspired by
              <code
                class="rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 font-mono text-[11.5px] text-[var(--fg-primary)]"
                >{{ activeMcpItem.refTag }}</code
              >
            </div>

            <!-- Tool call & returned payload -->
            <div
              class="rounded-xl border border-[var(--border-hair)] bg-[var(--bg-surface)] p-3.5 font-mono text-[11.5px] leading-relaxed"
            >
              <div
                class="mb-2.5 flex items-center justify-between border-b border-[var(--border-hair)] pb-2 text-[11px] text-[var(--fg-muted)]"
              >
                <span>shared-pool → get_item("{{ activeMcpItem.refTag }}")</span>
                <span class="rounded bg-[var(--bg-subtle)] px-1.5 py-0.5 text-[10px]">
                  image/webp
                </span>
              </div>

              <div class="space-y-1 text-[var(--fg-secondary)]">
                <div>
                  <span class="text-[var(--fg-muted)]">title:</span>
                  <span class="ml-1.5 text-[var(--fg-primary)]">"{{ activeMcpItem.title }}"</span>
                </div>
                <div>
                  <span class="text-[var(--fg-muted)]">space:</span>
                  <span class="ml-1.5 text-[var(--fg-primary)]">"{{ activeMcpItem.space }}"</span>
                </div>
                <div>
                  <span class="text-[var(--fg-muted)]">tags:</span>
                  <span class="ml-1.5 text-[var(--fg-primary)]"
                    >[{{ activeMcpItem.tags.map((t) => `"${t}"`).join(', ') }}]</span
                  >
                </div>
                <div class="pt-1 font-sans text-[12px] leading-snug text-[var(--fg-secondary)]">
                  {{ activeMcpItem.summary }}
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>

    <!-- Bottom editorial caption (inspired by Voice Aura reference, zero bloat) -->
    <div class="relative z-10 max-w-[440px] space-y-1.5">
      <h2 class="text-[21px] font-semibold tracking-tight leading-[1.22] text-balance">
        One quiet pool for every visual reference — and your AI agents.
      </h2>
      <p class="text-[12.5px] text-[var(--fg-muted)]">
        Web · Spatial Canvas · Firefox Extension · Telegram · MCP
      </p>
    </div>
  </section>
</template>

<style scoped>
.sp-auth-dots {
  background-image: radial-gradient(var(--border-strong) 1px, transparent 1px);
  background-size: 20px 20px;
}
</style>
