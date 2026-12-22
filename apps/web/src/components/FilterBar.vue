<script setup lang="ts">
import type { TagCount } from '@shared-pool/api-client'
import { useEventListener, useResizeObserver } from '@vueuse/core'
import { computed, nextTick, onMounted, ref, watch, type Ref } from 'vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useAppStore, type ItemKindFilter } from '@/stores/app'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'

const props = defineProps<{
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

const kindsScrollRef = ref<HTMLElement | null>(null)
const tagsScrollRef = ref<HTMLElement | null>(null)

const { maskStyle: kindsMaskStyle, update: updateKindsMask } = useEdgeFadeMask(kindsScrollRef)
const { maskStyle: tagsMaskStyle, update: updateTagsMask } = useEdgeFadeMask(tagsScrollRef)

const visibleTags = computed(() => {
  const top = props.tags.slice(0, 20)
  if (!app.activeTag || top.some((t) => t.tag === app.activeTag)) return top
  const activeMatch = props.tags.find((t) => t.tag === app.activeTag)
  return [activeMatch ?? { tag: app.activeTag, count: 0 }, ...top]
})

watch(
  () => visibleTags.value.map((t) => `${t.tag}:${t.count}`).join(','),
  () => nextTick(updateTagsMask),
)

onMounted(() => {
  nextTick(() => {
    updateKindsMask()
    updateTagsMask()
  })
})

function selectKind(id: ItemKindFilter, e: MouseEvent) {
  app.activeKind = id
  const btn = e.currentTarget as HTMLElement | null
  btn?.scrollIntoView({ behavior: 'smooth', inline: 'nearest', block: 'nearest' })
}

function toggleTag(tag: string, e: MouseEvent) {
  app.activeTag = app.activeTag === tag ? null : tag
  const btn = e.currentTarget as HTMLElement | null
  btn?.scrollIntoView({ behavior: 'smooth', inline: 'nearest', block: 'nearest' })
}
</script>

<template>
  <nav aria-label="Library filters" class="flex w-full flex-col gap-3 px-4 pt-20 pb-4 sm:px-6">
    <div class="flex flex-col gap-3 sm:flex-row sm:items-center sm:justify-between">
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

      <!-- Borderless tonal inline filter input -->
      <div class="relative w-full shrink-0 sm:w-64 lg:w-72">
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

    <!-- Scrollable tag filter chips with dynamic left/right fade -->
    <div
      v-if="visibleTags.length > 0"
      ref="tagsScrollRef"
      :style="tagsMaskStyle"
      class="-mx-1 -my-1 flex min-w-0 items-center gap-1.5 overflow-x-auto px-1 py-1 [scrollbar-width:none] [&::-webkit-scrollbar]:hidden"
    >
      <button
        v-for="t in visibleTags"
        :key="t.tag"
        type="button"
        :aria-pressed="app.activeTag === t.tag"
        class="pressable flex h-7 shrink-0 cursor-pointer items-center gap-1.5 rounded-full px-3 text-[12px] font-medium"
        :class="
          app.activeTag === t.tag
            ? 'bg-[var(--accent-tint)] text-[var(--focus-ring)]'
            : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
        "
        @click="toggleTag(t.tag, $event)"
      >
        <span>#{{ t.tag }}</span>
        <span class="font-mono text-[11px] text-[var(--fg-muted)] tabular-nums">{{ t.count }}</span>
      </button>
    </div>
  </nav>
</template>
