<script setup lang="ts">
import type { TagCount } from '@shared-pool/api-client'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { computed, nextTick, onBeforeUnmount, ref, watch } from 'vue'
import { cn } from '@/lib/cn'
import { MAX_FILTER_TAGS, useAppStore } from '@/stores/app'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'
import SolarTagLinear from '~icons/solar/tag-linear'

const props = defineProps<{
  tags: TagCount[]
  activeTags: string[]
  tagsError?: boolean
}>()

const emit = defineEmits<{
  toggle: [tag: string]
  clear: []
  retryTags: []
}>()

const app = useAppStore()
const open = ref(false)
let registeredOpen = false
const query = ref('')
const searchInput = ref<HTMLInputElement | null>(null)
const highlightedIndex = ref(0)
const rowElMap = new Map<number, HTMLElement>()

const activeSet = computed(() => new Set(props.activeTags))
const limitReached = computed(() => props.activeTags.length >= MAX_FILTER_TAGS)

function syncPopoverRegistration(isOpen: boolean) {
  if (isOpen && !registeredOpen) {
    registeredOpen = true
    app.trackPopoverOpen(1)
  } else if (!isOpen && registeredOpen) {
    registeredOpen = false
    app.trackPopoverOpen(-1)
  }
}

watch(open, syncPopoverRegistration)

watch(
  () => app.commandOpen,
  (isCmdOpen) => {
    if (isCmdOpen && open.value) {
      open.value = false
    }
  },
)

onBeforeUnmount(() => {
  syncPopoverRegistration(false)
})

// Keep URL-driven active tags visible even when they don't exist in the current space.
const allTags = computed<TagCount[]>(() => {
  const list = [...props.tags]
  for (const tag of props.activeTags) {
    if (!list.some((t) => t.tag === tag)) {
      list.push({ tag, count: 0 })
    }
  }
  return list
})

const filteredTags = computed<TagCount[]>(() => {
  const q = query.value.trim().toLowerCase().replace(/^#/, '')
  if (!q) return allTags.value
  return allTags.value.filter((t) => t.tag.toLowerCase().includes(q))
})

const activeOptionId = computed(() => {
  const idx = highlightedIndex.value
  return open.value && idx >= 0 && idx < filteredTags.value.length
    ? `tag-picker-option-${idx}`
    : undefined
})

function setRowRef(idx: number, el: Element | null) {
  if (el instanceof HTMLElement) {
    rowElMap.set(idx, el)
  } else {
    rowElMap.delete(idx)
  }
}

function scrollHighlightedIntoView() {
  const idx = highlightedIndex.value
  if (idx < 0 || idx >= filteredTags.value.length) return
  nextTick(() => rowElMap.get(idx)?.scrollIntoView({ block: 'nearest' }))
}

function onOpenChange(next: boolean) {
  open.value = next
  if (next) {
    query.value = ''
    highlightedIndex.value = 0
    void nextTick(() => searchInput.value?.focus())
  }
}

watch(filteredTags, (list) => {
  if (highlightedIndex.value >= list.length) {
    highlightedIndex.value = Math.max(0, list.length - 1)
  }
})

function onSearchKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  const list = filteredTags.value
  if (e.key === 'ArrowDown') {
    if (list.length === 0) return
    e.preventDefault()
    highlightedIndex.value = (highlightedIndex.value + 1) % list.length
    scrollHighlightedIntoView()
  } else if (e.key === 'ArrowUp') {
    if (list.length === 0) return
    e.preventDefault()
    highlightedIndex.value = (highlightedIndex.value - 1 + list.length) % list.length
    scrollHighlightedIntoView()
  } else if (e.key === 'Enter') {
    const item = list[highlightedIndex.value]
    if (!item) return
    e.preventDefault()
    if (limitReached.value && !activeSet.value.has(item.tag)) return
    emit('toggle', item.tag)
  }
}

function toggleTag(tag: string) {
  if (limitReached.value && !activeSet.value.has(tag)) return
  emit('toggle', tag)
}

defineExpose({
  openPicker: () => onOpenChange(true),
})
</script>

<template>
  <PopoverRoot :open="open" @update:open="onOpenChange">
    <PopoverTrigger as-child>
      <button
        type="button"
        :aria-label="
          activeTags.length > 0
            ? `Filter by tags (${activeTags.length} selected)`
            : 'Filter by tags'
        "
        :class="
          cn(
            'pressable flex h-7 shrink-0 cursor-pointer items-center gap-1 rounded-full px-2 text-[12px] font-medium',
            activeTags.length > 0
              ? 'bg-[var(--accent-tint)] text-[var(--accent-text)]'
              : 'text-[var(--fg-secondary)] hover:bg-[var(--bg-subtle)] hover:text-[var(--fg-primary)]',
          )
        "
        @click.stop
      >
        <SolarTagLinear aria-hidden="true" class="size-4 shrink-0" />
        <span class="hidden sm:inline">Tags</span>
        <span v-if="activeTags.length > 0" class="font-mono text-[11px] leading-none tabular-nums">
          {{ activeTags.length }}
        </span>
      </button>
    </PopoverTrigger>

    <PopoverPortal>
      <PopoverContent
        align="end"
        :side-offset="8"
        class="sp-overlay sp-pop-content z-[var(--z-popover)] w-72 overflow-hidden rounded-2xl p-1.5 sm:w-80"
      >
        <div class="sp-field sp-tag-picker-search flex h-9 items-center gap-2 rounded-xl px-2.5">
          <SolarMagniferLinear aria-hidden="true" class="size-4 shrink-0 text-[var(--fg-muted)]" />
          <input
            ref="searchInput"
            v-model="query"
            type="text"
            role="combobox"
            aria-label="Search tags"
            aria-autocomplete="list"
            :aria-expanded="open"
            aria-controls="tag-picker-listbox"
            :aria-activedescendant="activeOptionId"
            placeholder="Search tags…"
            autocomplete="off"
            spellcheck="false"
            class="min-w-0 flex-1 bg-transparent text-[13px] text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
            @keydown="onSearchKeydown"
          />
          <kbd v-if="activeTags.length > 0" class="sp-kbd font-mono">{{ activeTags.length }}</kbd>
        </div>

        <div class="mt-1 max-h-64 overflow-y-auto overscroll-contain p-0.5">
          <div
            v-show="filteredTags.length > 0"
            id="tag-picker-listbox"
            role="listbox"
            aria-label="Tags"
            aria-multiselectable="true"
          >
            <button
              v-for="(t, idx) in filteredTags"
              :id="`tag-picker-option-${idx}`"
              :key="t.tag"
              :ref="(el) => setRowRef(idx, el as Element | null)"
              type="button"
              role="option"
              :disabled="!activeSet.has(t.tag) && limitReached"
              :aria-selected="activeSet.has(t.tag)"
              tabindex="-1"
              :class="
                cn(
                  'flex h-8 w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 text-left text-[13px] disabled:cursor-not-allowed disabled:opacity-40',
                  activeSet.has(t.tag)
                    ? idx === highlightedIndex
                      ? 'bg-[var(--accent-tint)] font-medium text-[var(--accent-text)] ring-1 ring-inset ring-[var(--focus-ring)]/25'
                      : 'bg-[var(--accent-tint)] font-medium text-[var(--accent-text)]'
                    : cn(
                        'text-[var(--fg-secondary)]',
                        idx === highlightedIndex && 'bg-[var(--bg-hover)]',
                      ),
                )
              "
              @mouseenter="highlightedIndex = idx"
              @mousedown.prevent
              @click="toggleTag(t.tag)"
            >
              <span class="min-w-0 truncate">#{{ t.tag }}</span>
              <span class="flex shrink-0 items-center gap-1.5">
                <span class="font-mono text-[11px] text-[var(--fg-muted)] tabular-nums">
                  {{ t.count }}
                </span>
                <SolarCheckCircleBoldDuotone
                  v-if="activeSet.has(t.tag)"
                  aria-hidden="true"
                  class="size-4 text-[var(--accent-text)]"
                />
                <span v-else class="size-4" aria-hidden="true" />
              </span>
            </button>
          </div>
          <div
            v-if="filteredTags.length === 0 && tagsError && tags.length === 0 && !query.trim()"
            class="flex flex-col items-center gap-2 px-2.5 py-5 text-center"
          >
            <span class="text-[12px] text-[var(--fg-muted)]">Could not load tags</span>
            <button
              type="button"
              class="pressable cursor-pointer rounded-lg bg-[var(--bg-subtle)] px-2.5 py-1 text-[11.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
              @click="emit('retryTags')"
            >
              Retry
            </button>
          </div>
          <div
            v-else-if="filteredTags.length === 0"
            class="break-words [overflow-wrap:anywhere] px-2.5 py-5 text-center text-[12px] text-[var(--fg-muted)]"
          >
            {{ query.trim() ? `No tags match “${query.trim()}”` : 'No tags yet' }}
          </div>
        </div>

        <div
          class="mt-1 flex items-center justify-between gap-2 border-t border-[var(--border-hair)] px-2.5 pt-1.5 pb-1"
        >
          <span role="status" aria-live="polite" class="text-[11px] text-[var(--fg-muted)]">
            {{
              limitReached
                ? `Max ${MAX_FILTER_TAGS} tags selected`
                : activeTags.length >= 2
                  ? `Must include all ${activeTags.length}`
                  : activeTags.length === 1
                    ? '1 selected · matches all'
                    : 'Match all selected tags'
            }}
          </span>
          <button
            v-if="activeTags.length > 0"
            type="button"
            class="pressable cursor-pointer rounded-md px-1.5 py-0.5 text-[11.5px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
            @click="emit('clear')"
          >
            Clear tags
          </button>
        </div>
      </PopoverContent>
    </PopoverPortal>
  </PopoverRoot>
</template>

<style scoped>
.sp-tag-picker-search:focus-within {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.sp-tag-picker-search input:focus-visible {
  outline: none;
}
</style>
