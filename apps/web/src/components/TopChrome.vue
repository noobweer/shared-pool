<script setup lang="ts">
import type { Space } from '@shared-pool/api-client'
import { PopoverContent, PopoverPortal, PopoverRoot, PopoverTrigger } from 'reka-ui'
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import BrandLogo from '@/components/ui/BrandLogo.vue'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useTheme } from '@/composables/useTheme'
import { SEARCH_SHORTCUT } from '@/lib/shortcuts'
import { useAppStore } from '@/stores/app'
import SolarAddCircleLinear from '~icons/solar/add-circle-linear'
import SolarAltArrowDownLinear from '~icons/solar/alt-arrow-down-linear'
import SolarListLinear from '~icons/solar/list-linear'
import SolarMagniferLinear from '~icons/solar/magnifer-linear'
import SolarMoonLinear from '~icons/solar/moon-linear'
import SolarPenLinear from '~icons/solar/pen-linear'
import SolarSettingsLinear from '~icons/solar/settings-linear'
import SolarSun2Linear from '~icons/solar/sun-2-linear'
import SolarGridLinear from '~icons/solar/widget-4-linear'

const props = defineProps<{
  spaces: Space[]
  totalItems: number
}>()

const app = useAppStore()
const { resolvedTheme, toggleTheme } = useTheme()
const spacePopoverOpen = ref(false)
let registeredOpen = false

function syncPopoverRegistration(isOpen: boolean) {
  if (isOpen && !registeredOpen) {
    registeredOpen = true
    app.trackPopoverOpen(1)
  } else if (!isOpen && registeredOpen) {
    registeredOpen = false
    app.trackPopoverOpen(-1)
  }
}

watch(spacePopoverOpen, syncPopoverRegistration)

watch(
  () => app.commandOpen,
  (isCmdOpen) => {
    if (isCmdOpen && spacePopoverOpen.value) {
      spacePopoverOpen.value = false
    }
  },
)

onBeforeUnmount(() => {
  syncPopoverRegistration(false)
})

const currentSpace = computed(() => {
  if (app.activeSpaceId === 'all') return null
  return props.spaces.find((s) => s.id === app.activeSpaceId) ?? null
})

function pickSpace(id: string) {
  app.selectSpace(id)
  spacePopoverOpen.value = false
}

function switchView(mode: 'list' | 'canvas') {
  if (mode === 'canvas') {
    if (app.activeSpaceId === 'all') {
      const firstDesign = props.spaces.find((s) => !s.is_inbox) ?? props.spaces[0]
      if (!firstDesign) return
      app.selectSpace(firstDesign.id)
    }
  }
  app.setViewMode(mode)
}

const spaceLabel = computed(() => {
  if (app.activeSpaceId === 'all') return 'All Pool'
  if (currentSpace.value) return currentSpace.value.name
  return props.spaces.length === 0 ? 'Space' : 'All Pool'
})

const spaceCount = computed<number | null>(() => {
  if (currentSpace.value) return currentSpace.value.item_count
  if (app.activeSpaceId === 'all') return props.totalItems
  return null
})

const spaceSwitcherLabel = computed(() => {
  if (spaceCount.value === null) return `${spaceLabel.value} — switch space`
  const unit = spaceCount.value === 1 ? 'item' : 'items'
  return `${spaceLabel.value} (${spaceCount.value} ${unit}) — switch space`
})
</script>

<template>
  <header
    class="pointer-events-none fixed inset-x-0 top-0 z-[var(--z-chrome)] flex items-center justify-between gap-2 pl-[max(0.75rem,env(safe-area-inset-left))] pr-[max(0.75rem,env(safe-area-inset-right))] pt-[max(14px,env(safe-area-inset-top))] sm:pl-[max(1.5rem,env(safe-area-inset-left))] sm:pr-[max(1.5rem,env(safe-area-inset-right))] md:grid md:grid-cols-[1fr_auto_1fr]"
  >
    <!-- Left floating pill: Brand + Space switcher -->
    <div
      class="sp-pill pointer-events-auto flex h-11 min-w-0 shrink items-center gap-1 justify-self-start rounded-full px-1.5"
    >
      <div
        class="hidden size-8 shrink-0 items-center justify-center rounded-full bg-[var(--bg-subtle)] text-[var(--brand-mark)] sm:flex"
        aria-hidden="true"
      >
        <BrandLogo class="size-5" />
      </div>

      <PopoverRoot v-model:open="spacePopoverOpen">
        <PopoverTrigger as-child>
          <button
            type="button"
            :aria-label="spaceSwitcherLabel"
            class="pressable flex h-8 min-w-0 cursor-pointer items-center gap-1.5 rounded-full px-2.5 text-[13.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)] active:bg-[var(--bg-hover)] sm:gap-2 sm:px-3"
          >
            <KindIcon :name="currentSpace?.icon ?? 'all'" :active="true" size="size-4 shrink-0" />
            <span class="max-w-[100px] truncate sm:max-w-[200px]">
              {{ spaceLabel }}
            </span>
            <span
              class="hidden font-mono text-[12px] text-[var(--fg-muted)] tabular-nums sm:inline"
            >
              {{ spaceCount !== null ? spaceCount : '—' }}
            </span>
            <SolarAltArrowDownLinear
              aria-hidden="true"
              class="size-3.5 shrink-0 text-[var(--fg-muted)]"
            />
          </button>
        </PopoverTrigger>

        <PopoverPortal>
          <PopoverContent
            align="start"
            :side-offset="8"
            class="sp-overlay sp-pop-content z-[var(--z-popover)] w-64 rounded-2xl p-1.5"
          >
            <nav aria-label="Spaces">
              <div class="px-2.5 py-1.5 text-[11.5px] font-medium text-[var(--fg-muted)]">
                Spaces
              </div>
              <ul role="list" class="max-h-[60dvh] space-y-0.5 overflow-y-auto overscroll-contain">
                <li>
                  <button
                    type="button"
                    :aria-current="app.activeSpaceId === 'all' ? 'page' : undefined"
                    class="pressable flex h-9 w-full cursor-pointer items-center justify-between rounded-xl px-2.5 text-[13.5px]"
                    :class="
                      app.activeSpaceId === 'all'
                        ? 'bg-[var(--bg-subtle)] font-medium text-[var(--fg-primary)]'
                        : 'text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
                    "
                    @click="pickSpace('all')"
                  >
                    <span class="flex items-center gap-2.5">
                      <KindIcon name="all" :active="app.activeSpaceId === 'all'" size="size-4" />
                      <span>All Pool</span>
                    </span>
                    <span class="font-mono text-[12px] text-[var(--fg-muted)] tabular-nums">
                      {{ totalItems }}
                    </span>
                  </button>
                </li>

                <li v-for="sp in spaces" :key="sp.id" class="group/sp relative">
                  <button
                    type="button"
                    :aria-current="app.activeSpaceId === sp.id ? 'page' : undefined"
                    class="pressable flex h-9 w-full cursor-pointer items-center justify-between rounded-xl px-2.5 text-[13.5px]"
                    :class="
                      app.activeSpaceId === sp.id
                        ? 'bg-[var(--bg-subtle)] font-medium text-[var(--fg-primary)]'
                        : 'text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]'
                    "
                    @click="pickSpace(sp.id)"
                  >
                    <span class="flex min-w-0 items-center gap-2.5">
                      <KindIcon
                        :name="sp.icon"
                        :active="app.activeSpaceId === sp.id"
                        size="size-4 shrink-0"
                      />
                      <span class="truncate">{{ sp.name }}</span>
                    </span>
                    <span
                      class="font-mono text-[12px] text-[var(--fg-muted)] tabular-nums transition-opacity duration-120"
                      :class="
                        !sp.is_inbox &&
                        'group-hover/sp:opacity-0 group-focus-within/sp:opacity-0 [@media(hover:none)]:mr-7'
                      "
                    >
                      {{ sp.item_count }}
                    </span>
                  </button>

                  <button
                    v-if="!sp.is_inbox"
                    type="button"
                    :aria-label="`Edit or delete ${sp.name}`"
                    class="sp-sec-actions pressable absolute top-1/2 right-1 flex size-7 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-[var(--fg-muted)] opacity-0 transition-opacity duration-120 hover:bg-[var(--bg-subtle)] hover:text-[var(--fg-primary)] group-hover/sp:opacity-100 group-focus-within/sp:opacity-100 focus-visible:opacity-100"
                    @click.stop="
                      spacePopoverOpen = false;
                      app.editingSpaceId = sp.id
                    "
                  >
                    <SolarPenLinear aria-hidden="true" class="size-3.5" />
                  </button>
                </li>
              </ul>

              <div class="mt-1.5 pt-1.5 border-t border-[var(--border-hair)]">
                <button
                  type="button"
                  class="pressable flex h-9 w-full cursor-pointer items-center gap-2.5 rounded-xl px-2.5 text-[13px] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
                  @click="
                    spacePopoverOpen = false;
                    app.createSpaceOpen = true
                  "
                >
                  <SolarAddCircleLinear aria-hidden="true" class="size-4" />
                  <span>New space</span>
                </button>
              </div>
            </nav>
          </PopoverContent>
        </PopoverPortal>
      </PopoverRoot>
    </div>

    <!-- Center floating pill: View switcher + Quick Search -->
    <div
      class="sp-pill pointer-events-auto hidden h-11 items-center gap-1.5 justify-self-center rounded-full p-1 md:flex"
    >
      <div class="flex items-center gap-0.5 rounded-full bg-[var(--bg-subtle)] p-0.5">
        <button
          type="button"
          :aria-pressed="app.viewMode === 'list'"
          class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium"
          :class="
            app.viewMode === 'list'
              ? 'sp-active-pill'
              : 'text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]'
          "
          @click="switchView('list')"
        >
          <SolarListLinear aria-hidden="true" class="size-4" />
          <span>Library</span>
        </button>
        <button
          type="button"
          :aria-pressed="app.viewMode === 'canvas'"
          class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium"
          :class="
            app.viewMode === 'canvas'
              ? 'sp-active-pill'
              : 'text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]'
          "
          @click="switchView('canvas')"
        >
          <SolarGridLinear aria-hidden="true" class="size-4" />
          <span>Canvas</span>
        </button>
      </div>

      <button
        type="button"
        class="pressable flex h-9 cursor-pointer items-center gap-2.5 rounded-full px-3.5 text-[13px] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
        @click="app.commandOpen = true"
      >
        <SolarMagniferLinear aria-hidden="true" class="size-4" />
        <span>Search</span>
        <kbd class="sp-kbd">{{ SEARCH_SHORTCUT }}</kbd>
      </button>
    </div>

    <!-- Right floating pill: Quiet icon-only controls -->
    <div
      class="sp-pill pointer-events-auto flex h-11 shrink-0 items-center gap-0.5 justify-self-end rounded-full px-1.5"
    >
      <IconButton
        :label="app.viewMode === 'canvas' ? 'Switch to Library view' : 'Switch to Canvas view'"
        class="rounded-full md:hidden"
        @click="switchView(app.viewMode === 'canvas' ? 'list' : 'canvas')"
      >
        <SolarListLinear v-if="app.viewMode === 'canvas'" aria-hidden="true" class="size-[18px]" />
        <SolarGridLinear v-else aria-hidden="true" class="size-[18px]" />
      </IconButton>

      <IconButton
        label="Search"
        :shortcut="SEARCH_SHORTCUT"
        class="rounded-full md:hidden"
        @click="app.commandOpen = true"
      >
        <SolarMagniferLinear aria-hidden="true" class="size-[18px]" />
      </IconButton>

      <IconButton
        label="Add link or image"
        shortcut="N"
        class="rounded-full"
        @click="app.openQuickAdd()"
      >
        <SolarAddCircleLinear aria-hidden="true" class="size-[19px]" />
      </IconButton>

      <IconButton
        :label="resolvedTheme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'"
        class="hidden rounded-full sm:inline-flex"
        @click="toggleTheme()"
      >
        <SolarSun2Linear v-if="resolvedTheme === 'dark'" aria-hidden="true" class="size-[19px]" />
        <SolarMoonLinear v-else aria-hidden="true" class="size-[19px]" />
      </IconButton>

      <IconButton
        label="Settings & API tokens"
        class="rounded-full"
        @click="app.settingsOpen = true"
      >
        <SolarSettingsLinear aria-hidden="true" class="size-[19px]" />
      </IconButton>
    </div>
  </header>
</template>
