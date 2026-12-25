<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { reactive, watch } from 'vue'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { resolveMediaUrl } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarInboxInLinear from '~icons/solar/inbox-in-linear'

const props = defineProps<{
  items: Item[]
  open: boolean
}>()

const emit = defineEmits<{
  openTray: []
  closeTray: []
  placeItem: [item: Item, idx: number]
  placeAll: []
}>()

const failedIds = reactive<Record<string, boolean>>({})

watch(
  () => props.items.map((i) => `${i.id}:${i.thumb_url || i.media_url}`).join('|'),
  () => {
    for (const key of Object.keys(failedIds)) {
      delete failedIds[key]
    }
  },
)
</script>

<template>
  <aside
    v-if="items.length > 0"
    aria-label="Unplaced references"
    class="fixed top-[calc(max(12px,env(safe-area-inset-top))+56px)] right-[max(12px,env(safe-area-inset-right))] z-[var(--z-chrome)] select-text sm:right-[max(1.5rem,env(safe-area-inset-right))]"
  >
    <div v-if="!open" class="sp-pill rounded-full p-1">
      <button
        type="button"
        class="pressable flex h-8 cursor-pointer items-center gap-2 rounded-full px-3 text-[12.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
        @click="emit('openTray')"
      >
        <SolarInboxInLinear aria-hidden="true" class="size-4" />
        <span>Unplaced</span>
        <span class="font-mono text-[11.5px] text-[var(--fg-muted)] tabular-nums">
          {{ items.length }}
        </span>
      </button>
    </div>

    <div
      v-else
      class="sp-overlay flex max-h-[calc(100dvh-160px-env(safe-area-inset-top)-env(safe-area-inset-bottom))] w-[min(18rem,calc(100vw-24px-env(safe-area-inset-right)-env(safe-area-inset-left)))] flex-col overflow-hidden rounded-2xl"
    >
      <div
        class="flex items-center justify-between gap-2 border-b border-[var(--border-hair)] px-3.5 py-2.5"
      >
        <div class="flex items-center gap-2 text-[13px] font-medium">
          <SolarInboxInLinear aria-hidden="true" class="size-4 text-[var(--fg-secondary)]" />
          <span>Unplaced</span>
          <span class="font-mono text-[11.5px] text-[var(--fg-muted)] tabular-nums">
            {{ items.length }}
          </span>
        </div>

        <div class="flex items-center gap-1">
          <button
            type="button"
            class="pressable h-7 cursor-pointer rounded-lg bg-[var(--bg-subtle)] px-2 text-[11.5px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
            @click="emit('placeAll')"
          >
            Place all
          </button>
          <IconButton label="Collapse tray" size="sm" @click="emit('closeTray')">
            <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
          </IconButton>
        </div>
      </div>

      <div class="flex-1 space-y-1.5 overflow-y-auto overscroll-contain p-2">
        <button
          v-for="(it, idx) in items"
          :key="it.id"
          type="button"
          class="pressable flex w-full cursor-pointer items-center gap-2.5 rounded-xl bg-[var(--bg-subtle)] p-2 text-left hover:bg-[var(--bg-hover)]"
          @click="emit('placeItem', it, idx)"
        >
          <img
            v-if="(it.thumb_url || it.media_url) && !failedIds[it.id]"
            :src="resolveMediaUrl(it.thumb_url || it.media_url)"
            alt=""
            class="size-10 shrink-0 rounded-lg object-cover"
            @error="failedIds[it.id] = true"
          />
          <div
            v-else
            class="flex size-10 shrink-0 items-center justify-center rounded-lg bg-[var(--bg-surface)] text-[var(--fg-muted)]"
          >
            <KindIcon :name="it.kind" size="size-4" />
          </div>
          <div class="min-w-0 flex-1">
            <div class="truncate text-[12.5px] font-medium text-[var(--fg-primary)]">
              {{ it.title || it.domain }}
            </div>
            <div class="truncate text-[11px] text-[var(--fg-muted)]">Click to place on board</div>
          </div>
        </button>
      </div>
    </div>
  </aside>
</template>
