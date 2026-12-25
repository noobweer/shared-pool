<script setup lang="ts">
import type { Item, Space } from '@shared-pool/api-client'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import {
  type ComponentPublicInstance,
  computed,
  nextTick,
  onBeforeUnmount,
  reactive,
  ref,
  watch,
} from 'vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useCopyTag } from '@/composables/useCopyTag'
import { useTheme } from '@/composables/useTheme'
import { api, resolveMediaUrl } from '@/lib/api'
import { useAppStore } from '@/stores/app'
import SolarAddCircleLinear from '~icons/solar/add-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'
import SolarMoonLinear from '~icons/solar/moon-linear'

const props = defineProps<{
  open: boolean
  spaces: Space[]
}>()

const emit = defineEmits<{
  'update:open': [v: boolean]
  selectItem: [item: Item]
}>()

const app = useAppStore()
const { copyRef } = useCopyTag()
const { toggleTheme } = useTheme()

const query = ref('')
const searchMode = ref<'auto' | 'lexical' | 'semantic'>('auto')
const effectiveSearchMode = ref<string>('')
const results = ref<Item[]>([])
const loading = ref(false)
const hasFetched = ref(false)
const searchError = ref(false)
const activeIndex = ref(0)
const failedImgIds = reactive<Record<string, boolean>>({})
const rowElMap = new Map<string, HTMLElement>()
let searchAbort: AbortController | null = null
let resettingOnOpen = false

const searchModeLabels: Record<'auto' | 'lexical' | 'semantic', string> = {
  auto: 'Auto',
  lexical: 'Text',
  semantic: 'Semantic',
}

function cycleSearchMode() {
  const order: ('auto' | 'lexical' | 'semantic')[] = ['auto', 'semantic', 'lexical']
  const next = order[(order.indexOf(searchMode.value) + 1) % order.length] ?? 'auto'
  cancelScheduledSearch()
  searchMode.value = next
  effectiveSearchMode.value = ''
  if (props.open && query.value.trim()) {
    void executeSearch(query.value)
  }
}

function setRowRef(key: string, el: Element | ComponentPublicInstance | null) {
  if (el instanceof HTMLElement) {
    rowElMap.set(key, el)
  } else {
    rowElMap.delete(key)
  }
}

const matchingSpaces = computed(() => {
  const q = query.value.trim().toLowerCase()
  if (!q) return props.spaces
  return props.spaces.filter((sp) => sp.name.toLowerCase().includes(q))
})

const quickActions = [
  { id: 'add-item', label: 'Add new link or image', shortcut: 'N' },
  { id: 'toggle-theme', label: 'Toggle dark / light theme', shortcut: undefined },
] as const

const totalNavCount = computed(
  () => results.value.length + matchingSpaces.value.length + quickActions.length,
)

const activeOptionId = computed(() => {
  if (activeIndex.value < results.value.length) {
    const active = results.value[activeIndex.value]
    return active ? `cmd-item-${active.id}` : undefined
  }
  const spaceOffset = activeIndex.value - results.value.length
  if (spaceOffset < matchingSpaces.value.length) {
    const sp = matchingSpaces.value[spaceOffset]
    return sp ? `cmd-space-${sp.id}` : undefined
  }
  const action = quickActions[spaceOffset - matchingSpaces.value.length]
  return action ? `cmd-action-${action.id}` : undefined
})

const showSemanticFallbackHint = computed(
  () =>
    searchMode.value === 'semantic' &&
    effectiveSearchMode.value === 'lexical' &&
    query.value.trim() !== '' &&
    !loading.value &&
    hasFetched.value &&
    !searchError.value,
)

let searchTimer: ReturnType<typeof setTimeout> | null = null

function cancelScheduledSearch() {
  if (searchTimer !== null) {
    clearTimeout(searchTimer)
    searchTimer = null
  }
  searchAbort?.abort()
}

async function executeSearch(q: string) {
  searchAbort?.abort()
  const controller = new AbortController()
  searchAbort = controller
  loading.value = true
  searchError.value = false
  try {
    const trimmed = q.trim()
    const { data, error } = await api.GET('/api/v1/items', {
      params: {
        query: {
          q: trimmed || undefined,
          mode: searchMode.value,
          limit: trimmed ? 12 : 3,
        },
      },
      signal: controller.signal,
    })
    if (controller.signal.aborted) return
    if (error) {
      results.value = []
      effectiveSearchMode.value = ''
      activeIndex.value = 0
      searchError.value = true
      hasFetched.value = true
      return
    }
    results.value = data?.items ?? []
    effectiveSearchMode.value = data?.search_mode ?? ''
    activeIndex.value = 0
    hasFetched.value = true
  } catch {
    if (!controller.signal.aborted) {
      results.value = []
      effectiveSearchMode.value = ''
      activeIndex.value = 0
      searchError.value = true
      hasFetched.value = true
    }
  } finally {
    if (searchAbort === controller) {
      loading.value = false
    }
  }
}

function runSearch(q: string) {
  if (searchTimer !== null) clearTimeout(searchTimer)
  searchTimer = setTimeout(() => {
    searchTimer = null
    if (props.open) void executeSearch(q)
  }, 140)
}

onBeforeUnmount(() => {
  cancelScheduledSearch()
})

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      resettingOnOpen = query.value !== ''
      query.value = ''
      effectiveSearchMode.value = ''
      results.value = []
      searchError.value = false
      hasFetched.value = false
      loading.value = true
      activeIndex.value = 0
      Object.keys(failedImgIds).forEach((k) => delete failedImgIds[k])
      void executeSearch('')
      nextTick(() => {
        resettingOnOpen = false
      })
    } else {
      cancelScheduledSearch()
      rowElMap.clear()
    }
  },
)

watch(query, (q) => {
  if (!props.open || resettingOnOpen) return
  effectiveSearchMode.value = ''
  loading.value = true
  searchError.value = false
  runSearch(q)
})

function pickItem(item: Item) {
  emit('selectItem', item)
  emit('update:open', false)
}

function pickSpace(id: string) {
  app.selectSpace(id)
  emit('update:open', false)
}

function runQuickAction(id: (typeof quickActions)[number]['id']) {
  if (id === 'add-item') {
    emit('update:open', false)
    app.openQuickAdd()
  } else {
    toggleTheme()
    emit('update:open', false)
  }
}

function scrollActiveIntoView() {
  let key = ''
  if (activeIndex.value < results.value.length) {
    key = `item:${results.value[activeIndex.value]?.id ?? ''}`
  } else {
    const spaceOffset = activeIndex.value - results.value.length
    if (spaceOffset < matchingSpaces.value.length) {
      key = `space:${matchingSpaces.value[spaceOffset]?.id ?? ''}`
    } else {
      const action = quickActions[spaceOffset - matchingSpaces.value.length]
      key = action ? `action:${action.id}` : ''
    }
  }
  if (!key || key.endsWith(':')) return
  nextTick(() => rowElMap.get(key)?.scrollIntoView({ block: 'nearest' }))
}

function onInputKeydown(e: KeyboardEvent) {
  if (e.isComposing || totalNavCount.value === 0) return
  if (e.key === 'ArrowDown') {
    e.preventDefault()
    activeIndex.value = (activeIndex.value + 1) % totalNavCount.value
    scrollActiveIntoView()
  } else if (e.key === 'ArrowUp') {
    e.preventDefault()
    activeIndex.value = (activeIndex.value - 1 + totalNavCount.value) % totalNavCount.value
    scrollActiveIntoView()
  } else if (e.key === 'Enter') {
    if (activeIndex.value < results.value.length) {
      const picked = results.value[activeIndex.value]
      if (picked) {
        e.preventDefault()
        pickItem(picked)
      }
      return
    }
    const spaceOffset = activeIndex.value - results.value.length
    if (spaceOffset < matchingSpaces.value.length) {
      const sp = matchingSpaces.value[spaceOffset]
      if (sp) {
        e.preventDefault()
        pickSpace(sp.id)
      }
      return
    }
    const action = quickActions[spaceOffset - matchingSpaces.value.length]
    if (action) {
      e.preventDefault()
      runQuickAction(action.id)
    }
  }
}
</script>

<template>
  <!-- Intentionally zero open/close animation (high-frequency keyboard action) -->
  <DialogRoot :open="open" @update:open="emit('update:open', $event)">
    <DialogPortal>
      <DialogOverlay class="fixed inset-0 z-[var(--z-modal)] bg-black/35" />
      <DialogContent
        class="sp-overlay fixed top-[14%] left-1/2 z-[var(--z-modal)] w-[calc(100vw-24px)] max-w-[540px] -translate-x-1/2 overflow-hidden rounded-2xl focus:outline-none"
      >
        <DialogTitle class="sr-only">Command palette</DialogTitle>
        <span class="sr-only" aria-live="polite">
          Search mode: {{ searchModeLabels[searchMode] }}
        </span>

        <div class="flex items-center gap-2 border-b border-[var(--border-hair)] px-3.5 py-2.5">
          <label for="command-palette-search" class="sr-only">
            Search saved references, tags, notes, or spaces
          </label>
          <SolarMagniferLinear aria-hidden="true" class="size-4 shrink-0 text-[var(--fg-muted)]" />
          <input
            id="command-palette-search"
            v-model="query"
            type="text"
            role="combobox"
            aria-autocomplete="list"
            :aria-expanded="totalNavCount > 0"
            :aria-controls="totalNavCount > 0 ? 'command-palette-listbox' : undefined"
            :aria-activedescendant="activeOptionId"
            autofocus
            placeholder="Search saved references, tags, notes, or spaces…"
            class="min-w-0 flex-1 bg-transparent text-[13.5px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)] focus:outline-none"
            @keydown="onInputKeydown"
          />
          <button
            type="button"
            class="pressable flex min-h-7 shrink-0 cursor-pointer items-center rounded-md bg-[var(--bg-subtle)] px-2.5 font-mono text-[10.5px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)] sm:min-h-6"
            :title="`Search mode: ${searchModeLabels[searchMode]} (click to switch)`"
            :aria-label="`Search mode: ${searchModeLabels[searchMode]}. Switch mode`"
            @mousedown.prevent
            @click="cycleSearchMode"
          >
            {{ searchModeLabels[searchMode] }}
          </button>
          <kbd class="sp-kbd hidden sm:inline-flex">Esc</kbd>
        </div>

        <div
          id="command-palette-listbox"
          role="listbox"
          aria-label="Search results"
          :aria-busy="loading"
          class="max-h-[60dvh] overflow-y-auto p-1.5"
        >
          <div
            v-if="showSemanticFallbackHint"
            class="mb-1.5 rounded-lg bg-[var(--bg-subtle)] px-2.5 py-1.5 text-[11.5px] text-[var(--fg-secondary)]"
          >
            Semantic unavailable — showing lexical results
          </div>

          <!-- Matching items -->
          <div v-if="results.length > 0" class="mb-2">
            <div
              class="flex items-center justify-between px-2 py-1 text-[11px] font-medium text-[var(--fg-muted)]"
            >
              <span>{{ query.trim() ? 'Matches' : 'Recent saves' }}</span>
              <span
                v-if="
                  query.trim() &&
                  (effectiveSearchMode === 'hybrid' || effectiveSearchMode === 'semantic')
                "
                class="rounded bg-[var(--accent-tint)] px-1.5 py-0.5 font-mono text-[10px] tracking-wide text-[var(--focus-ring)] uppercase"
              >
                {{ effectiveSearchMode }}
              </span>
            </div>
            <div
              v-for="(item, idx) in results"
              :id="`cmd-item-${item.id}`"
              :key="item.id"
              :ref="(el) => setRowRef(`item:${item.id}`, el)"
              role="option"
              :aria-selected="idx === activeIndex"
              class="group flex items-center justify-between gap-2 rounded-xl px-1.5 py-1"
              :class="idx === activeIndex ? 'bg-[var(--bg-hover)]' : 'hover:bg-[var(--bg-hover)]'"
              @mouseenter="activeIndex = idx"
            >
              <button
                type="button"
                class="flex min-w-0 flex-1 cursor-pointer items-center gap-3 rounded-lg px-1.5 py-1 text-left"
                @click="pickItem(item)"
              >
                <img
                  v-if="(item.thumb_url || item.media_url) && !failedImgIds[item.id]"
                  :src="resolveMediaUrl(item.thumb_url || item.media_url)"
                  alt=""
                  class="size-8 shrink-0 rounded-lg object-cover"
                  @error="failedImgIds[item.id] = true"
                />
                <div
                  v-else
                  class="flex size-8 shrink-0 items-center justify-center rounded-lg bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
                >
                  <KindIcon :name="item.kind" size="size-4" />
                </div>
                <div class="min-w-0">
                  <div class="truncate text-[13.5px] font-medium text-[var(--fg-primary)]">
                    {{ item.title || item.domain }}
                  </div>
                  <div class="truncate text-[12px] text-[var(--fg-muted)]">
                    {{ item.space_name }} · {{ item.domain || item.kind }}
                  </div>
                </div>
              </button>

              <button
                type="button"
                :aria-label="`Copy ${item.ref_tag}`"
                class="pressable flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--bg-subtle)] px-2 font-mono text-[11px] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
                @click="copyRef(item.ref_tag)"
              >
                <SolarCopyLinear aria-hidden="true" class="size-3.5" />
                <span>{{ item.ref_tag }}</span>
              </button>
            </div>
          </div>

          <div
            v-else-if="searchError"
            class="px-3 py-6 text-center text-[12px] text-[var(--danger)]"
          >
            Search failed. Check your connection and try again.
          </div>

          <div
            v-else-if="loading && !hasFetched"
            class="px-3 py-6 text-center text-[12px] text-[var(--fg-muted)]"
          >
            Searching…
          </div>

          <div
            v-else-if="!loading && hasFetched && query.trim() && matchingSpaces.length === 0"
            class="break-words [overflow-wrap:anywhere] px-3 py-6 text-center text-[12px] text-[var(--fg-muted)]"
          >
            No references match "{{ query }}"
          </div>

          <!-- Spaces (always filtered live as you type!) -->
          <div v-if="matchingSpaces.length > 0" class="border-t border-[var(--border-hair)] pt-1.5">
            <div class="px-2 py-1 text-[11px] font-medium text-[var(--fg-muted)]">Switch space</div>
            <div class="grid grid-cols-2 gap-0.5">
              <button
                v-for="(sp, sIdx) in matchingSpaces"
                :id="`cmd-space-${sp.id}`"
                :key="sp.id"
                :ref="(el) => setRowRef(`space:${sp.id}`, el)"
                role="option"
                :aria-selected="activeIndex === results.length + sIdx"
                type="button"
                class="flex cursor-pointer items-center justify-between rounded-lg px-2 py-1.5 text-[12.5px] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
                :class="
                  activeIndex === results.length + sIdx
                    ? 'bg-[var(--bg-hover)] text-[var(--fg-primary)]'
                    : ''
                "
                @mouseenter="activeIndex = results.length + sIdx"
                @click="pickSpace(sp.id)"
              >
                <span class="flex min-w-0 items-center gap-2">
                  <KindIcon :name="sp.icon" size="size-3.5" />
                  <span class="truncate">{{ sp.name }}</span>
                </span>
                <span class="font-mono text-[10.5px] text-[var(--fg-muted)] tabular-nums">{{
                  sp.item_count
                }}</span>
              </button>
            </div>
          </div>

          <!-- Quick Actions -->
          <div class="mt-1.5 border-t border-[var(--border-hair)] pt-1.5">
            <div class="px-2 py-1 text-[11px] font-medium text-[var(--fg-muted)]">Actions</div>
            <button
              v-for="(action, aIdx) in quickActions"
              :id="`cmd-action-${action.id}`"
              :key="action.id"
              :ref="(el) => setRowRef(`action:${action.id}`, el)"
              role="option"
              :aria-selected="activeIndex === results.length + matchingSpaces.length + aIdx"
              type="button"
              class="flex w-full cursor-pointer items-center justify-between rounded-lg px-2 py-1.5 text-[12.5px] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
              :class="
                activeIndex === results.length + matchingSpaces.length + aIdx
                  ? 'bg-[var(--bg-hover)] text-[var(--fg-primary)]'
                  : 'text-[var(--fg-secondary)]'
              "
              @mouseenter="activeIndex = results.length + matchingSpaces.length + aIdx"
              @click="runQuickAction(action.id)"
            >
              <span class="flex items-center gap-2">
                <SolarAddCircleLinear
                  v-if="action.id === 'add-item'"
                  aria-hidden="true"
                  class="size-4"
                />
                <SolarMoonLinear v-else aria-hidden="true" class="size-4" />
                <span>{{ action.label }}</span>
              </span>
              <kbd v-if="action.shortcut" class="sp-kbd">{{ action.shortcut }}</kbd>
            </button>
          </div>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
