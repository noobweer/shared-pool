<script setup lang="ts">
import IconButton from '@/components/ui/IconButton.vue'
import SolarAddFolderLinear from '~icons/solar/add-folder-linear'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarFullScreenSquareLinear from '~icons/solar/full-screen-square-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'
import SolarMagniferZoomInLinear from '~icons/solar/magnifer-zoom-in-linear'
import SolarMagniferZoomOutLinear from '~icons/solar/magnifer-zoom-out-linear'
import SolarMapLinear from '~icons/solar/map-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

defineProps<{
  zoom: number
  minimapOpen: boolean
}>()

const search = defineModel<string>('search', { required: true })

const emit = defineEmits<{
  zoomOut: []
  zoomIn: []
  resetZoom: []
  fitAll: []
  createSection: []
  searchEnter: []
  openAutoOrganize: []
  toggleMinimap: []
}>()
</script>

<template>
  <!-- Desktop Bottom-Left Zoom Pill -->
  <div
    class="sp-pill fixed bottom-4 left-[max(1.5rem,env(safe-area-inset-left))] z-[var(--z-chrome)] hidden h-10 items-center gap-0.5 rounded-full px-1.5 md:flex"
  >
    <IconButton label="Zoom out" size="sm" class="rounded-full" @click="emit('zoomOut')">
      <SolarMagniferZoomOutLinear aria-hidden="true" class="size-4" />
    </IconButton>
    <button
      type="button"
      aria-label="Reset zoom to 100%"
      title="Reset zoom to 100%"
      class="pressable flex h-7 min-w-[48px] cursor-pointer items-center justify-center rounded-full px-1.5 font-mono text-[12px] text-[var(--fg-secondary)] tabular-nums hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
      @click="emit('resetZoom')"
    >
      {{ Math.round(zoom * 100) }}%
    </button>
    <IconButton label="Zoom in" size="sm" class="rounded-full" @click="emit('zoomIn')">
      <SolarMagniferZoomInLinear aria-hidden="true" class="size-4" />
    </IconButton>
    <IconButton label="Fit all" size="sm" class="rounded-full" @click="emit('fitAll')">
      <SolarFullScreenSquareLinear aria-hidden="true" class="size-4" />
    </IconButton>
  </div>

  <!-- Unified Bottom Controls: Non-overlapping row on mobile; Center dock + Right minimap button on desktop -->
  <div
    class="pointer-events-none fixed right-[max(0.75rem,env(safe-area-inset-right))] bottom-[max(14px,env(safe-area-inset-bottom))] left-[max(0.75rem,env(safe-area-inset-left))] z-[var(--z-chrome)] flex items-center gap-2 md:contents"
  >
    <div
      class="sp-pill pointer-events-auto flex h-11 min-w-0 flex-1 items-center gap-1.5 rounded-full px-2 md:fixed md:bottom-4 md:left-1/2 md:z-[var(--z-chrome)] md:w-auto md:flex-none md:-translate-x-1/2"
    >
      <IconButton
        label="New section frame"
        size="sm"
        class="shrink-0 rounded-full"
        @click="emit('createSection')"
      >
        <SolarAddFolderLinear aria-hidden="true" class="size-[18px]" />
      </IconButton>

      <div class="relative min-w-0 flex-1 md:w-52 md:flex-none">
        <label for="canvas-search-input" class="sr-only">Find on canvas</label>
        <SolarMagniferLinear
          aria-hidden="true"
          class="pointer-events-none absolute top-1/2 left-2.5 size-3.5 -translate-y-1/2 text-[var(--fg-muted)]"
        />
        <input
          id="canvas-search-input"
          v-model="search"
          type="search"
          placeholder="Find on canvas…"
          class="sp-field h-8 w-full select-text rounded-full pr-7 pl-8 text-[12.5px] placeholder:text-[var(--fg-muted)]"
          @keydown.enter="(e: KeyboardEvent) => !e.isComposing && emit('searchEnter')"
        />
        <button
          v-if="search"
          type="button"
          aria-label="Clear canvas search"
          class="absolute top-1/2 right-1.5 flex size-6 -translate-y-1/2 cursor-pointer items-center justify-center rounded-full text-[var(--fg-muted)] hover:text-[var(--fg-primary)]"
          @click="search = ''"
        >
          <SolarCloseCircleLinear aria-hidden="true" class="size-3.5" />
        </button>
      </div>

      <IconButton
        label="AI Auto-organize canvas"
        size="sm"
        class="shrink-0 rounded-full"
        @click="emit('openAutoOrganize')"
      >
        <SolarStarsMinimalisticLinear aria-hidden="true" class="size-[18px]" />
      </IconButton>
    </div>

    <div
      class="sp-pill pointer-events-auto flex h-11 shrink-0 items-center rounded-full px-1 md:fixed md:right-[max(1.5rem,env(safe-area-inset-right))] md:bottom-4 md:z-[var(--z-chrome)]"
    >
      <IconButton
        :label="minimapOpen ? 'Hide minimap' : 'Show minimap'"
        :active="minimapOpen"
        class="rounded-full"
        @click="emit('toggleMinimap')"
      >
        <SolarMapLinear aria-hidden="true" class="size-[19px]" />
      </IconButton>
    </div>
  </div>
</template>
