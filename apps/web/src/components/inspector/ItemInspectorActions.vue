<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import IconButton from '@/components/ui/IconButton.vue'
import { safeHttpUrl } from '@/lib/api'
import SolarArrowRightUpLinear from '~icons/solar/arrow-right-up-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarFullScreenLinear from '~icons/solar/full-screen-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

defineProps<{
  item: Item
  copied: boolean
  reEnriching: boolean
  aiConfigured?: boolean
  mobile?: boolean
}>()

const emit = defineEmits<{
  copyRef: []
  zoom: [item: Item]
  reEnrich: []
  close: []
}>()
</script>

<template>
  <div
    class="flex items-center justify-between gap-2 border-b border-[var(--border-hair)]"
    :class="mobile ? 'px-3.5 pt-1 pb-3' : 'px-4 py-3'"
  >
    <div class="flex min-w-0 items-center gap-1.5">
      <a
        v-if="safeHttpUrl(item.url)"
        :href="safeHttpUrl(item.url)"
        target="_blank"
        rel="noopener noreferrer"
        class="pressable sp-active-pill inline-flex shrink-0 items-center gap-1.5 font-medium"
        :class="mobile ? 'h-9 rounded-xl px-3 text-[13.5px]' : 'h-8 rounded-lg px-3 text-[13px]'"
      >
        <span>Open</span>
        <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
      </a>

      <button
        v-else-if="item.media_url"
        type="button"
        class="pressable sp-active-pill inline-flex shrink-0 cursor-pointer items-center gap-1.5 font-medium"
        :class="mobile ? 'h-9 rounded-xl px-3 text-[13.5px]' : 'h-8 rounded-lg px-3 text-[13px]'"
        @click="emit('zoom', item)"
      >
        <SolarFullScreenLinear aria-hidden="true" class="size-4" />
        <span>Zoom</span>
      </button>

      <button
        type="button"
        :aria-label="`Copy reference tag ${item.ref_tag}`"
        class="pressable flex min-w-0 cursor-pointer items-center gap-1.5 bg-[var(--bg-subtle)] font-mono text-[11.5px] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
        :class="mobile ? 'h-9 rounded-xl px-2' : 'h-8 rounded-lg px-2.5 font-medium'"
        @click="emit('copyRef')"
      >
        <SolarCheckCircleBoldDuotone
          v-if="copied"
          aria-hidden="true"
          class="size-3.5 shrink-0 text-[var(--focus-ring)]"
        />
        <SolarCopyLinear v-else aria-hidden="true" class="size-3.5 shrink-0" />
        <span class="truncate">{{ item.ref_tag }}</span>
      </button>
    </div>

    <div class="flex shrink-0 items-center" :class="mobile ? 'gap-0.5' : 'gap-1'">
      <IconButton
        v-if="safeHttpUrl(item.url) && item.media_url"
        label="Zoom image"
        :size="mobile ? 'md' : 'sm'"
        @click="emit('zoom', item)"
      >
        <SolarFullScreenLinear aria-hidden="true" class="size-[18px]" />
      </IconButton>
      <span
        class="inline-flex"
        :title="
          aiConfigured === false ? 'AI not configured — add Gemini key in Settings' : undefined
        "
      >
        <IconButton
          :label="
            aiConfigured === false
              ? 'AI not configured — add Gemini key in Settings'
              : 'Re-run AI tagging'
          "
          :size="mobile ? 'md' : 'sm'"
          :disabled="reEnriching || aiConfigured === false"
          @click="emit('reEnrich')"
        >
          <SolarStarsMinimalisticLinear
            aria-hidden="true"
            class="size-[18px]"
            :class="reEnriching && 'animate-pulse opacity-60'"
          />
        </IconButton>
      </span>
      <IconButton
        :label="mobile ? 'Close' : 'Close inspector'"
        :shortcut="mobile ? undefined : 'Esc'"
        :size="mobile ? 'md' : 'sm'"
        @click="emit('close')"
      >
        <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
      </IconButton>
    </div>
  </div>
</template>
