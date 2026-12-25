<script setup lang="ts">
import type { TagCount } from '@shared-pool/api-client'
import { useEventListener, usePreferredReducedMotion, useResizeObserver } from '@vueuse/core'
import { computed, nextTick, onMounted, ref, watch, type Ref } from 'vue'
import TagFilterPopover from '@/components/TagFilterPopover.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { MAX_FILTER_TAGS, useAppStore, type ItemKindFilter } from '@/stores/app'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'

const props = defineProps<{
  tags: TagCount[]
  tagsError?: boolean
}>()

const emit = defineEmits<{
  retryTags: []
}>()

const app = useAppStore()

const kinds: { id: ItemKindFilter; label: string }[] = [
  { id: 'all', label: 'All' },
  { id: 'web', label: 'Web' },
  { id: 'pinterest', label: 'Pinterest' },
  { id: 'x', label: 'X' },
  { id: 'reddit', label: 'Reddit' },
  { id: 'youtube', label: 'YouTube' },
  { id: 'image', label: 'Images' },
]

function useEdgeFadeMask(elRef: Ref<HTMLElement | null>) {
  const canLeft = ref(false)
  const canRight = ref(false)

  function update() {
    const el = elRef.value
    if (!el) {
      canLeft.value = false
      canRight.value = false
      return
    }
    const maxScroll = el.scrollWidth - el.clientWidth
    canLeft.value = el.scrollLeft > 4
    canRight.value = maxScroll > 4 && el.scrollLeft < maxScroll - 4
  }

  useEventListener(elRef, 'scroll', update, { passive: true })
  useResizeObserver(elRef, update)
  onMounted(() => nextTick(update))

  const maskStyle = computed(() => {
    if (canLeft.value && canRight.value) {
      const grad =
        'linear-gradient(to right, transparent 0px, #000 28px, #000 calc(100% - 28px), transparent 100%)'
      return { maskImage: grad, WebkitMaskImage: grad }
    }
    if (canRight.value) {
      const grad = 'linear-gradient(to right, #000 0px, #000 calc(100% - 28px), transparent 100%)'
      return { maskImage: grad, WebkitMaskImage: grad }
    }
    if (canLeft.value) {
      const grad = 'linear-gradient(to right, transparent 0px, #000 28px, #000 100%)'
      return { maskImage: grad, WebkitMaskImage: grad }
    }
    return {}
  })

  return { maskStyle, update }
}

const preferredReducedMotion = usePreferredReducedMotion()
const kindsScrollRef = ref<HTMLElement | null>(null)
const { maskStyle: kindsMaskStyle, update: updateKindsMask } = useEdgeFadeMask(kindsScrollRef)

function selectKind(id: ItemKindFilter, e: MouseEvent) {
  app.activeKind = id
  const btn = e.currentTarget as HTMLElement | null
  btn?.scrollIntoView({
    behavior: preferredReducedMotion.value === 'reduce' ? 'auto' : 'smooth',
    inline: 'nearest',
    block: 'nearest',
  })
}

/* --- Smart tag search ------------------------------------------------------ */

const inputEl = ref<HTMLInputElement | null>(null)
const inputFocused = ref(false)
const dismissed = ref(false)
const tagMode = ref(false)
const tagQuery = ref('')
const highlightedIndex = ref(-1)
const hasNavigatedSuggestion = ref(false)
const suggestionElMap = new Map<number, HTMLElement>()

const tagsViewportEl = ref<HTMLElement | null>(null)
const tagsMeasureEl = ref<HTMLElement | null>(null)
const tagPickerRef = ref<InstanceType<typeof TagFilterPopover> | null>(null)
const visibleTagCount = ref<number | null>(null)

const TOKEN_GAP = 4
const INPUT_MIN_WIDTH = 64

function overflowCountWidth(hidden: number) {
  return hidden >= 10 ? 44 : 36
}

const visibleTags = computed(() =>
  visibleTagCount.value === null ? app.activeTags : app.activeTags.slice(0, visibleTagCount.value),
)
const overflowTags = computed(() => app.activeTags.slice(visibleTags.value.length))

function updateVisibleTags() {
  const tags = app.activeTags
  if (tags.length === 0) {
    visibleTagCount.value = null
    return
  }
  const viewport = tagsViewportEl.value
  const measure = tagsMeasureEl.value
  if (!viewport || !measure) return

  const available = viewport.clientWidth - INPUT_MIN_WIDTH - TOKEN_GAP
  if (available <= 0) {
    visibleTagCount.value = 0
    return
  }

  const widths = Array.from(measure.children).map((el) => (el as HTMLElement).offsetWidth)

  const total =
    widths.reduce((sum, width) => sum + width, 0) + TOKEN_GAP * Math.max(0, tags.length - 1)
  if (total <= available) {
    visibleTagCount.value = null
    return
  }

  const fits = (count: number) => {
    const hidden = tags.length - count
    if (hidden <= 0) return true
    let used = overflowCountWidth(hidden)
    if (count > 0) {
      used += TOKEN_GAP * count
      for (let i = 0; i < count; i++) {
        used += widths[i] ?? 0
      }
    }
    return used <= available
  }

  let count = tags.length - 1
  while (count > 0 && !fits(count)) {
    count--
  }
  visibleTagCount.value = count
}

const inputValue = computed(() => (tagMode.value ? `#${tagQuery.value}` : app.searchQuery))
const tagFragment = computed(() => tagQuery.value.trim().toLowerCase())

const availableTags = computed<TagCount[]>(() => {
  const active = new Set(app.activeTags)
  return props.tags.filter((t) => !active.has(t.tag))
})

const suggestions = computed<TagCount[]>(() => {
  const pool = availableTags.value
  if (tagMode.value) {
    return tagFragment.value
      ? pool.filter((t) => t.tag.toLowerCase().includes(tagFragment.value))
      : pool.slice(0, 8)
  }
  const q = app.searchQuery.trim().toLowerCase().replace(/^#/, '')
  if (!q) return pool.slice(0, 8)
  return pool.filter((t) => t.tag.toLowerCase().includes(q)).slice(0, 8)
})

const suggestionsVisible = computed(() => {
  if (!inputFocused.value || dismissed.value) return false
  if (suggestions.value.length > 0) return true
  return tagMode.value && tagFragment.value !== ''
})

const tagLimitReached = computed(() => app.activeTags.length >= MAX_FILTER_TAGS)

const suggestionHeading = computed(() => {
  if (tagLimitReached.value) return `Max ${MAX_FILTER_TAGS} tags selected`
  if (tagMode.value) {
    if (tagFragment.value) return `Tags matching #${tagFragment.value}`
    return app.activeTags.length > 0 ? 'Add another tag' : 'Filter by tag'
  }
  if (app.searchQuery.trim()) return 'Matching tags'
  return app.activeTags.length > 0 ? 'Add another tag' : 'Filter by tag'
})

const activeOptionId = computed(() => {
  if (!suggestionsVisible.value) return undefined
  const idx = highlightedIndex.value
  return idx >= 0 && idx < suggestions.value.length ? `library-tag-option-${idx}` : undefined
})

watch(
  () => suggestions.value.length,
  (len) => {
    if (len === 0) {
      highlightedIndex.value = -1
    } else if (highlightedIndex.value >= len) {
      highlightedIndex.value = len - 1
    } else if (tagMode.value && highlightedIndex.value < 0) {
      highlightedIndex.value = 0
    }
  },
)

watch(suggestionsVisible, (visible) => {
  if (!visible) {
    hasNavigatedSuggestion.value = false
    highlightedIndex.value = tagMode.value ? 0 : -1
  }
})

watch(tagMode, (isTagMode) => {
  hasNavigatedSuggestion.value = false
  highlightedIndex.value = isTagMode ? 0 : -1
})

watch(inputValue, () => {
  hasNavigatedSuggestion.value = false
  highlightedIndex.value = tagMode.value ? 0 : -1
})

watch(
  () => app.activeTags.join('\u0000'),
  () => nextTick(updateVisibleTags),
)

useResizeObserver(tagsViewportEl, () => nextTick(updateVisibleTags))

watch(
  () => app.activeSpaceId,
  () => {
    tagMode.value = false
    tagQuery.value = ''
    dismissed.value = false
    hasNavigatedSuggestion.value = false
    highlightedIndex.value = -1
  },
)

watch(
  () => app.activeTags.length,
  (nextLen, prevLen) => {
    if (nextLen === 0 && prevLen > 0 && tagMode.value) {
      tagMode.value = false
      tagQuery.value = ''
    }
  },
)

function setSuggestionRef(idx: number, el: Element | null) {
  if (el instanceof HTMLElement) {
    suggestionElMap.set(idx, el)
  } else {
    suggestionElMap.delete(idx)
  }
}

function scrollHighlightedIntoView() {
  const idx = highlightedIndex.value
  if (idx < 0 || idx >= suggestions.value.length) return
  nextTick(() => suggestionElMap.get(idx)?.scrollIntoView({ block: 'nearest' }))
}

function removeTagAndFocus(tag: string) {
  app.removeTag(tag)
  nextTick(() => inputEl.value?.focus())
}

function focusInput() {
  inputEl.value?.focus()
}

function onFocus() {
  inputFocused.value = true
  dismissed.value = false
}

function onBlur() {
  inputFocused.value = false
  dismissed.value = false
}

function onInput(e: Event) {
  const value = (e.target as HTMLInputElement).value
  dismissed.value = false
  hasNavigatedSuggestion.value = false
  if (value.startsWith('#')) {
    tagMode.value = true
    tagQuery.value = value.slice(1)
    highlightedIndex.value = 0
    if (app.searchQuery) app.searchQuery = ''
  } else {
    tagMode.value = false
    tagQuery.value = ''
    highlightedIndex.value = -1
    app.searchQuery = value
  }
}

function clearInput() {
  tagMode.value = false
  tagQuery.value = ''
  app.searchQuery = ''
  dismissed.value = false
  hasNavigatedSuggestion.value = false
  highlightedIndex.value = -1
  focusInput()
}

function selectSuggestion(tag: string) {
  if (tagLimitReached.value) return
  app.toggleTag(tag)
  tagMode.value = false
  tagQuery.value = ''
  app.searchQuery = ''
  dismissed.value = false
  hasNavigatedSuggestion.value = false
  highlightedIndex.value = -1
  focusInput()
}

function onKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  const list = suggestions.value

  if (e.key === 'ArrowDown') {
    if (list.length === 0) return
    e.preventDefault()
    if (!suggestionsVisible.value) {
      dismissed.value = false
      hasNavigatedSuggestion.value = true
      highlightedIndex.value = 0
      return
    }
    hasNavigatedSuggestion.value = true
    highlightedIndex.value =
      highlightedIndex.value < 0 ? 0 : (highlightedIndex.value + 1) % list.length
    scrollHighlightedIntoView()
  } else if (e.key === 'ArrowUp') {
    if (!suggestionsVisible.value || list.length === 0) return
    e.preventDefault()
    hasNavigatedSuggestion.value = true
    highlightedIndex.value =
      highlightedIndex.value < 0
        ? list.length - 1
        : (highlightedIndex.value - 1 + list.length) % list.length
    scrollHighlightedIntoView()
  } else if (e.key === 'Enter') {
    if (!suggestionsVisible.value) return
    if (tagMode.value || hasNavigatedSuggestion.value) {
      const item = list[highlightedIndex.value]
      if (!item) return
      e.preventDefault()
      if (tagLimitReached.value) {
        app.toggleTag(item.tag)
        return
      }
      selectSuggestion(item.tag)
    } else {
      e.preventDefault()
      dismissed.value = true
    }
  } else if (e.key === 'Escape') {
    if (suggestionsVisible.value) {
      e.preventDefault()
      e.stopPropagation()
      dismissed.value = true
      return
    }
    if (inputValue.value !== '') {
      e.preventDefault()
      e.stopPropagation()
      clearInput()
    }
  } else if (e.key === 'Backspace') {
    const target = e.target as HTMLInputElement
    if (target.value === '' && app.activeTags.length > 0) {
      e.preventDefault()
      const last = app.activeTags[app.activeTags.length - 1]
      if (last) app.removeTag(last)
      hasNavigatedSuggestion.value = false
      highlightedIndex.value = tagMode.value ? 0 : -1
    }
  }
}

function resetTagMode() {
  tagMode.value = false
  tagQuery.value = ''
  dismissed.value = false
  hasNavigatedSuggestion.value = false
  highlightedIndex.value = -1
}

defineExpose({
  resetTagMode,
})

onMounted(() => {
  updateVisibleTags()
  nextTick(() => {
    updateKindsMask()
    updateVisibleTags()
  })
})
</script>

<template>
  <nav
    aria-label="Library filters"
    class="flex w-full flex-col gap-3 pt-[max(5rem,calc(env(safe-area-inset-top,0px)+3.75rem))] pr-[max(1rem,env(safe-area-inset-right))] pb-4 pl-[max(1rem,env(safe-area-inset-left))] sm:flex-row sm:items-center sm:justify-between sm:gap-4 sm:pr-[max(1.5rem,env(safe-area-inset-right))] sm:pl-[max(1.5rem,env(safe-area-inset-left))]"
  >
    <!-- Horizontally scrollable source filter pills with dynamic left/right edge fade -->
    <div
      ref="kindsScrollRef"
      :style="kindsMaskStyle"
      class="-mx-1 -my-1 flex min-w-0 w-full flex-1 items-center gap-1.5 overflow-x-auto px-1 py-1 [scroll-snap-type:x_proximity] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <button
        v-for="k in kinds"
        :key="k.id"
        type="button"
        :aria-pressed="app.activeKind === k.id"
        class="pressable flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium [scroll-snap-align:start]"
        :class="
          app.activeKind === k.id
            ? 'sp-active-pill'
            : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
        "
        @click="selectKind(k.id, $event)"
      >
        <KindIcon v-if="k.id !== 'all'" :name="k.id" size="size-4" />
        <span>{{ k.label }}</span>
      </button>
    </div>

    <!-- Smart filter field: inline tag tokens + text/#tag search + tag picker -->
    <div class="relative w-full min-w-0 shrink-0 sm:w-[360px] lg:w-[440px]">
      <div
        class="sp-field sp-tag-search flex h-9 w-full cursor-text flex-nowrap items-center gap-1.5 rounded-[18px] pr-1 pl-3 text-[13px]"
        @click="focusInput"
      >
        <SolarMagniferLinear
          aria-hidden="true"
          class="pointer-events-none size-4 shrink-0 text-[var(--fg-muted)]"
        />

        <div ref="tagsViewportEl" class="flex min-w-0 flex-1 items-center gap-1 overflow-hidden">
          <span
            v-for="tag in visibleTags"
            :key="tag"
            class="inline-flex h-6 max-w-[120px] shrink-0 items-center gap-0.5 rounded-full bg-[var(--accent-tint)] pr-0.5 pl-2 text-[12px] font-medium text-[var(--accent-text)]"
          >
            <span class="min-w-0 truncate">#{{ tag }}</span>
            <button
              type="button"
              :aria-label="`Remove tag ${tag}`"
              class="pressable flex size-6 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--accent-text)] hover:bg-[var(--bg-hover)]"
              @click.stop="removeTagAndFocus(tag)"
            >
              <SolarCloseCircleLinear aria-hidden="true" class="size-3.5" />
            </button>
          </span>

          <button
            v-if="overflowTags.length > 0"
            type="button"
            :aria-label="`Show ${overflowTags.length} more selected tags: ${overflowTags.map((t) => `#${t}`).join(', ')}`"
            :title="overflowTags.map((t) => `#${t}`).join(', ')"
            class="pressable inline-flex h-6 shrink-0 cursor-pointer items-center rounded-full bg-[var(--bg-surface)] px-2 text-[11.5px] font-medium text-[var(--fg-secondary)] tabular-nums shadow-[var(--shadow-card)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
            @mousedown.prevent
            @click.stop="tagPickerRef?.openPicker()"
          >
            +{{ overflowTags.length }}
          </button>

          <input
            ref="inputEl"
            id="library-filter-input"
            :value="inputValue"
            type="text"
            role="combobox"
            aria-label="Filter references"
            aria-autocomplete="list"
            :aria-expanded="suggestionsVisible"
            :aria-controls="
              suggestionsVisible && suggestions.length > 0 ? 'library-tag-listbox' : undefined
            "
            :aria-activedescendant="activeOptionId"
            enterkeyhint="search"
            autocomplete="off"
            autocapitalize="off"
            spellcheck="false"
            :placeholder="app.activeTags.length > 0 ? 'Search…' : 'Filter titles, notes, #tags…'"
            class="sp-tag-search-input h-7 min-w-[64px] flex-1 bg-transparent text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)]"
            @focus="onFocus"
            @blur="onBlur"
            @input="onInput"
            @keydown="onKeydown"
          />
        </div>

        <button
          type="button"
          aria-label="Clear search"
          :tabindex="inputValue ? 0 : -1"
          :aria-hidden="!inputValue"
          class="pressable flex size-7 shrink-0 cursor-pointer items-center justify-center rounded-full text-[var(--fg-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
          :class="!inputValue && 'invisible pointer-events-none'"
          @click.stop="clearInput"
        >
          <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
        </button>

        <span aria-hidden="true" class="mx-0.5 h-5 w-px shrink-0 bg-[var(--border-hair)]" />

        <TagFilterPopover
          ref="tagPickerRef"
          :tags="tags"
          :tags-error="tagsError"
          :active-tags="app.activeTags"
          @toggle="app.toggleTag($event)"
          @clear="app.clearTags()"
          @retry-tags="emit('retryTags')"
        />
      </div>

      <!-- Hidden mirror used to measure token widths for the +N overflow chip -->
      <div
        ref="tagsMeasureEl"
        aria-hidden="true"
        class="pointer-events-none invisible absolute top-0 left-0 flex h-0 items-center gap-1 overflow-hidden"
      >
        <span
          v-for="tag in app.activeTags"
          :key="tag"
          class="inline-flex h-6 max-w-[120px] shrink-0 items-center gap-0.5 rounded-full pr-0.5 pl-2 text-[12px] font-medium"
        >
          <span class="min-w-0 truncate">#{{ tag }}</span>
          <span class="size-6 shrink-0" />
        </span>
      </div>

      <div
        v-if="suggestionsVisible"
        id="library-tag-suggestions"
        class="sp-overlay sp-suggestions-pop absolute top-full right-0 left-0 z-[var(--z-popover)] mt-2 max-h-[min(320px,40dvh)] origin-top overflow-y-auto overscroll-contain rounded-2xl p-1.5"
      >
        <div class="px-2.5 py-1 text-[11px] font-medium text-[var(--fg-muted)]">
          {{ suggestionHeading }}
        </div>

        <div
          v-if="suggestions.length > 0"
          id="library-tag-listbox"
          role="listbox"
          aria-label="Tag suggestions"
        >
          <button
            v-for="(t, idx) in suggestions"
            :id="`library-tag-option-${idx}`"
            :key="t.tag"
            :ref="(el) => setSuggestionRef(idx, el as Element | null)"
            type="button"
            role="option"
            :disabled="tagLimitReached"
            :aria-selected="idx === highlightedIndex"
            tabindex="-1"
            class="flex h-8 w-full items-center justify-between gap-2 rounded-lg px-2.5 text-left text-[13px] disabled:cursor-not-allowed disabled:opacity-40"
            :class="[
              tagLimitReached ? 'cursor-not-allowed' : 'cursor-pointer',
              idx === highlightedIndex
                ? 'bg-[var(--bg-hover)] text-[var(--fg-primary)]'
                : 'text-[var(--fg-secondary)]',
            ]"
            @mouseenter="highlightedIndex = idx"
            @mousedown.prevent
            @click="selectSuggestion(t.tag)"
          >
            <span class="min-w-0 truncate">#{{ t.tag }}</span>
            <span class="shrink-0 font-mono text-[11px] text-[var(--fg-muted)] tabular-nums">
              {{ t.count }}
            </span>
          </button>
        </div>
        <div
          v-else
          class="break-words [overflow-wrap:anywhere] px-2.5 py-4 text-center text-[12px] text-[var(--fg-muted)]"
        >
          No tags match “#{{ tagFragment }}”
        </div>

        <div
          v-if="!tagMode"
          class="mt-1 border-t border-[var(--border-hair)] px-2.5 pt-1.5 pb-1 text-[11px] text-[var(--fg-muted)]"
        >
          Type
          <span class="font-mono text-[11px] text-[var(--fg-secondary)]">#</span>
          to search tags directly
        </div>
      </div>
    </div>
  </nav>
</template>

<style scoped>
.sp-tag-search:focus-within {
  outline: 2px solid var(--focus-ring);
  outline-offset: 2px;
}

.sp-tag-search-input:focus-visible {
  outline: none;
}

.sp-suggestions-pop {
  opacity: 1;
  transform: scale(1);
  transition:
    opacity 140ms var(--ease-out),
    transform 140ms var(--ease-out);

  @starting-style {
    opacity: 0;
    transform: scale(0.97);
  }
}

@media (prefers-reduced-motion: reduce) {
  .sp-suggestions-pop {
    transform: none !important;
    transition: opacity 100ms ease-out !important;
  }
}
</style>
