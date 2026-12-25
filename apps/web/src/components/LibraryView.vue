<script setup lang="ts">
import type { Item, Space, TagCount } from '@shared-pool/api-client'
import { ref } from 'vue'
import FilterBar from '@/components/FilterBar.vue'
import ItemCard from '@/components/ItemCard.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { PASTE_SHORTCUT } from '@/lib/shortcuts'
import { useAppStore, type ItemKindFilter } from '@/stores/app'
import SolarAddCircleLinear from '~icons/solar/add-circle-linear'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarGalleryAddLinear from '~icons/solar/gallery-add-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

defineProps<{
  activeSpace: Space | null
  activeSpaceId: string
  spaces: Space[]
  items: Item[]
  tags: TagCount[]
  tagsError?: boolean
  selectedItemId: string | null
  isPending: boolean
  isFetching?: boolean
  isError: boolean
  hasActiveFilters: boolean
}>()

const emit = defineEmits<{
  openItem: [id: string]
  openTriage: []
  openQuickAdd: []
  clearFilters: []
  retry: []
  retryTags: []
}>()

const app = useAppStore()
const filterBarRef = ref<InstanceType<typeof FilterBar> | null>(null)

const KIND_LABELS: Record<Exclude<ItemKindFilter, 'all'>, string> = {
  web: 'Web',
  pinterest: 'Pinterest',
  x: 'X',
  reddit: 'Reddit',
  youtube: 'YouTube',
  image: 'Images',
}

function onClearFilters() {
  filterBarRef.value?.resetTagMode()
  emit('clearFilters')
}
</script>

<template>
  <FilterBar
    ref="filterBarRef"
    :tags="tags"
    :tags-error="tagsError"
    @retry-tags="emit('retryTags')"
  />

  <!-- Inbox AI Triage Bar -->
  <div
    v-if="activeSpace?.is_inbox && activeSpace.item_count > 0"
    class="flex w-full items-center justify-between gap-3 px-4 pb-4 sm:px-6"
  >
    <div class="flex min-w-0 items-center gap-2 text-[13px] text-[var(--fg-secondary)]">
      <span class="shrink-0 font-mono text-[12px] text-[var(--fg-primary)] tabular-nums">
        {{ activeSpace.item_count }}
      </span>
      <span class="truncate">unsorted item(s) in Inbox</span>
    </div>
    <button
      type="button"
      class="pressable flex h-8 shrink-0 cursor-pointer items-center gap-1.5 whitespace-nowrap rounded-full bg-[var(--accent-tint)] px-3.5 text-[12.5px] font-medium text-[var(--focus-ring)]"
      @click="emit('openTriage')"
    >
      <SolarStarsMinimalisticLinear aria-hidden="true" class="size-4 shrink-0" />
      <span>Auto-sort Inbox</span>
    </button>
  </div>

  <main id="pool-main" tabindex="-1" class="w-full px-4 focus:outline-none sm:px-6">
    <h1 class="sr-only">
      {{
        activeSpaceId === 'all'
          ? 'All Pool references'
          : (spaces.find((s) => s.id === activeSpaceId)?.name ?? 'Space references')
      }}
    </h1>

    <!-- Loading skeletons -->
    <div
      v-if="isPending"
      class="columns-1 gap-4 sm:columns-2 md:columns-3 lg:columns-4 xl:columns-5 2xl:columns-6"
    >
      <div
        v-for="n in 8"
        :key="n"
        class="sp-card-surface mb-4 break-inside-avoid overflow-hidden rounded-2xl"
      >
        <div
          class="animate-pulse bg-[var(--bg-subtle)]"
          :style="{ height: `${160 + (n % 3) * 60}px` }"
        />
        <div class="space-y-2 p-3.5">
          <div class="h-4 w-3/4 animate-pulse rounded bg-[var(--bg-subtle)]" />
          <div class="h-3 w-1/2 animate-pulse rounded bg-[var(--bg-subtle)]" />
        </div>
      </div>
    </div>

    <!-- Error State -->
    <div v-else-if="isError" class="mx-auto mt-20 flex max-w-xs flex-col items-center text-center">
      <h2 class="text-[14px] font-semibold text-balance">Failed to load references</h2>
      <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
        Could not fetch items from the server. Check your connection and retry.
      </p>
      <button
        type="button"
        class="pressable sp-active-pill mt-4 h-9 cursor-pointer rounded-full px-4 text-[12.5px] font-medium"
        @click="emit('retry')"
      >
        Retry
      </button>
    </div>

    <!-- Masonry Grid -->
    <div
      v-else-if="items.length > 0"
      :aria-busy="isFetching && !isPending ? 'true' : undefined"
      class="columns-1 gap-4 transition-opacity duration-150 sm:columns-2 md:columns-3 lg:columns-4 xl:columns-5 2xl:columns-6"
      :class="isFetching && !isPending && 'opacity-70'"
    >
      <ItemCard
        v-for="item in items"
        :key="item.id"
        :item="item"
        :selected="selectedItemId === item.id"
        :show-space="activeSpaceId === 'all'"
        @open="emit('openItem', $event.id)"
      />
    </div>

    <!-- Filtered Zero State -->
    <div
      v-else-if="hasActiveFilters"
      class="mx-auto mt-20 flex max-w-sm flex-col items-center text-center"
    >
      <h2 class="text-[14px] font-semibold text-balance">No matching references</h2>
      <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
        Try adjusting your search query, source category, or tag filter.
      </p>
      <div class="mt-3 flex max-w-full flex-wrap items-center justify-center gap-1.5">
        <button
          v-if="app.activeKind !== 'all'"
          type="button"
          :aria-label="`Remove source filter ${KIND_LABELS[app.activeKind]}`"
          class="pressable inline-flex h-7 cursor-pointer items-center gap-1 rounded-full bg-[var(--bg-subtle)] pr-1.5 pl-2.5 text-[12px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
          @click="app.activeKind = 'all'"
        >
          <KindIcon :name="app.activeKind" size="size-3.5 shrink-0" />
          <span>{{ KIND_LABELS[app.activeKind] }}</span>
          <SolarCloseCircleLinear aria-hidden="true" class="size-3.5 text-[var(--fg-muted)]" />
        </button>

        <button
          v-for="tag in app.activeTags"
          :key="tag"
          type="button"
          :aria-label="`Remove tag filter ${tag}`"
          class="pressable inline-flex h-7 max-w-full cursor-pointer items-center gap-1 rounded-full bg-[var(--accent-tint)] pr-1.5 pl-2.5 text-[12px] font-medium text-[var(--focus-ring)] hover:opacity-90"
          @click="app.removeTag(tag)"
        >
          <span class="min-w-0 truncate">#{{ tag }}</span>
          <SolarCloseCircleLinear aria-hidden="true" class="size-3.5 shrink-0" />
        </button>

        <button
          v-if="app.searchQuery.trim()"
          type="button"
          :aria-label="`Clear search query ${app.searchQuery.trim()}`"
          class="pressable inline-flex h-7 max-w-full cursor-pointer items-center gap-1 rounded-full bg-[var(--bg-subtle)] pr-1.5 pl-2.5 text-[12px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
          @click="app.searchQuery = ''"
        >
          <span class="min-w-0 max-w-[180px] truncate">“{{ app.searchQuery.trim() }}”</span>
          <SolarCloseCircleLinear
            aria-hidden="true"
            class="size-3.5 shrink-0 text-[var(--fg-muted)]"
          />
        </button>
      </div>
      <button
        type="button"
        class="pressable mt-4 h-9 cursor-pointer rounded-full bg-[var(--bg-subtle)] px-4 text-[12.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
        @click="onClearFilters"
      >
        Clear filters
      </button>
    </div>

    <!-- Empty State -->
    <div v-else class="mx-auto mt-20 flex max-w-xs flex-col items-center text-center">
      <div
        class="mb-3 flex size-11 items-center justify-center rounded-2xl bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
      >
        <SolarGalleryAddLinear class="size-5" />
      </div>
      <h2 class="text-[14px] font-semibold text-balance">Nothing in this view yet</h2>
      <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
        Paste any link or screenshot anywhere with <kbd class="sp-kbd">{{ PASTE_SHORTCUT }}</kbd>,
        drag an image in, or add your first reference.
      </p>
      <button
        type="button"
        class="pressable sp-active-pill mt-4 flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-4 text-[12.5px] font-medium"
        @click="emit('openQuickAdd')"
      >
        <SolarAddCircleLinear class="size-4" />
        <span>Add reference</span>
      </button>
    </div>
  </main>
</template>
