<script setup lang="ts">
import type { TagCount } from '@shared-pool/api-client'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useAppStore, type ItemKindFilter } from '@/stores/app'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'

defineProps<{
  tags: TagCount[]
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
</script>

<template>
  <nav aria-label="Library filters" class="flex w-full flex-col gap-3 px-4 pt-20 pb-4 sm:px-6">
    <div class="flex flex-wrap items-center justify-between gap-3">
      <!-- Swipeable horizontal source filter pills -->
      <div
        class="flex items-center gap-1.5 overflow-x-auto pb-0.5 [scroll-snap-type:x_proximity] [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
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
          @click="app.activeKind = k.id"
        >
          <KindIcon v-if="k.id !== 'all'" :name="k.id" size="size-4" />
          <span>{{ k.label }}</span>
        </button>
      </div>

      <!-- Borderless tonal inline filter input -->
      <div class="relative w-full sm:w-72">
        <label for="library-filter-input" class="sr-only">Filter references</label>
        <SolarMagniferLinear
          aria-hidden="true"
          class="pointer-events-none absolute top-1/2 left-3 size-4 -translate-y-1/2 text-[var(--fg-muted)]"
        />
        <input
          id="library-filter-input"
          v-model="app.searchQuery"
          type="search"
          enterkeyhint="search"
          placeholder="Filter titles, notes, tags…"
          class="sp-field h-9 w-full rounded-full pr-9 pl-9 text-[13px] placeholder:text-[var(--fg-muted)]"
        />
        <button
          v-if="app.searchQuery"
          type="button"
          aria-label="Clear filter"
          class="absolute top-1/2 right-1.5 flex size-7 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full text-[var(--fg-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
          @click="app.searchQuery = ''"
        >
          <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
        </button>
      </div>
    </div>

    <!-- Tag filter chips (lives here in filter bar, NOT cluttering every card) -->
    <div
      v-if="tags.length > 0"
      class="flex items-center gap-1.5 overflow-x-auto pb-0.5 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <button
        v-for="t in tags.slice(0, 20)"
        :key="t.tag"
        type="button"
        :aria-pressed="app.activeTag === t.tag"
        class="pressable flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 text-[12px] font-medium"
        :class="
          app.activeTag === t.tag
            ? 'bg-[var(--accent-tint)] text-[var(--focus-ring)]'
            : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
        "
        @click="app.activeTag = app.activeTag === t.tag ? null : t.tag"
      >
        <span>#{{ t.tag }}</span>
        <span class="font-mono text-[11px] opacity-65 tabular-nums">{{ t.count }}</span>
      </button>
    </div>
  </nav>
</template>
