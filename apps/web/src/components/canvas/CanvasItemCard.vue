<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { computed, ref, watch } from 'vue'
import type { ItemRect } from '@/components/canvas/canvasMath'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { resolveMediaUrl, safeHttpUrl } from '@/lib/api'
import SolarArrowRightUpLinear from '~icons/solar/arrow-right-up-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCopyLinear from '~icons/solar/copy-linear'

const props = defineProps<{
  item: Item
  rect: ItemRect
  dragging: boolean
  selected: boolean
  dimmed: boolean
  copied: boolean
}>()

const emit = defineEmits<{
  pointerDown: [e: PointerEvent]
  open: []
  copyRef: []
}>()

const imgFailed = ref(false)
watch(
  () => [props.item.id, props.item.thumb_url, props.item.media_url],
  () => {
    imgFailed.value = false
  },
)

const hasMedia = computed(() => Boolean(props.item.thumb_url || props.item.media_url))
const hasKnownAspect = computed(() => props.item.media_width > 0 && props.item.media_height > 0)
const mediaBoxStyle = computed(() => {
  if (!hasMedia.value || !hasKnownAspect.value) return undefined
  return { aspectRatio: `${props.item.media_width} / ${props.item.media_height}` }
})

function openExternal() {
  const safe = safeHttpUrl(props.item.url)
  if (safe) window.open(safe, '_blank', 'noopener,noreferrer')
}
</script>

<template>
  <article
    tabindex="0"
    :aria-label="item.title || item.domain || 'Saved reference'"
    class="sp-card sp-card-surface sp-squircle group absolute touch-none overflow-hidden rounded-2xl"
    :class="[
      dragging && 'z-20 shadow-[var(--shadow-overlay)]',
      selected && 'ring-2 ring-[var(--focus-ring)]',
      dimmed && 'opacity-20',
    ]"
    :style="{
      left: `${rect.x}px`,
      top: `${rect.y}px`,
      width: `${rect.w}px`,
    }"
    @pointerdown="emit('pointerDown', $event)"
    @keydown.enter.self="emit('open')"
    @keydown.space.self.prevent="emit('open')"
  >
    <div
      v-if="hasMedia"
      class="w-full overflow-hidden bg-[var(--bg-subtle)]"
      :class="hasKnownAspect ? 'max-h-[380px]' : 'aspect-[16/10]'"
      :style="mediaBoxStyle"
    >
      <img
        v-if="!imgFailed"
        :src="resolveMediaUrl(item.thumb_url || item.media_url)"
        :alt="item.title || 'Saved preview'"
        :width="item.media_width || undefined"
        :height="item.media_height || undefined"
        draggable="false"
        class="block h-full w-full object-cover object-top"
        @error="imgFailed = true"
      />
      <div v-else class="flex h-full w-full items-center justify-center text-[var(--fg-muted)]">
        <KindIcon :name="item.kind" size="size-6 opacity-55" />
      </div>
    </div>
    <div
      v-else
      class="flex h-24 w-full items-center justify-center bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
    >
      <KindIcon :name="item.kind" size="size-6 opacity-55" />
    </div>

    <div class="space-y-1 p-3">
      <h3
        class="line-clamp-2 break-words [overflow-wrap:anywhere] text-[13.5px] font-medium leading-snug text-[var(--fg-primary)]"
      >
        {{ item.title || item.domain }}
      </h3>
      <div class="flex items-center gap-1.5 text-[11.5px] text-[var(--fg-muted)]">
        <KindIcon :name="item.kind" size="size-3.5 shrink-0" />
        <span class="truncate">{{ item.domain || item.kind }}</span>
      </div>
    </div>

    <div
      class="sp-card-actions absolute top-2 right-2 z-10 flex items-center gap-1 rounded-xl bg-[var(--bg-surface)]/92 p-1 backdrop-blur-md shadow-[var(--shadow-pill)]"
    >
      <IconButton
        :label="copied ? 'Copied' : `Copy ${item.ref_tag}`"
        size="sm"
        class="rounded-lg"
        @click="emit('copyRef')"
      >
        <SolarCheckCircleBoldDuotone
          v-if="copied"
          aria-hidden="true"
          class="size-4 text-[var(--focus-ring)]"
        />
        <SolarCopyLinear v-else aria-hidden="true" class="size-4" />
      </IconButton>
      <IconButton
        v-if="safeHttpUrl(item.url)"
        label="Open link"
        size="sm"
        class="sp-active-pill rounded-lg"
        @click="openExternal"
      >
        <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
      </IconButton>
    </div>
  </article>
</template>
