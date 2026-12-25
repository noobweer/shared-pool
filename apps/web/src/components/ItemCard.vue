<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { computed, ref, watch } from 'vue'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { useCopyTag } from '@/composables/useCopyTag'
import { resolveMediaUrl, safeHttpUrl } from '@/lib/api'
import SolarArrowRightUpLinear from '~icons/solar/arrow-right-up-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarDocumentTextLinear from '~icons/solar/document-text-linear'

const props = defineProps<{
  item: Item
  selected?: boolean
  showSpace?: boolean
}>()

const emit = defineEmits<{
  open: [item: Item]
}>()

const { activeCopiedRef, copyRef } = useCopyTag()

const isCopied = computed(() => activeCopiedRef.value === props.item.ref_tag)
const imgFailed = ref(false)
watch(
  () => [props.item.thumb_url, props.item.media_url],
  () => {
    imgFailed.value = false
  },
)

const hasMedia = computed(() => Boolean(props.item.thumb_url || props.item.media_url))
const hasKnownAspect = computed(() => props.item.media_width > 0 && props.item.media_height > 0)

// Only clamp extreme tall infographics; standard 16:9 YouTube, 4:3, and pins render uncropped
const isUltraTall = computed(() => {
  if (hasKnownAspect.value) {
    return props.item.media_height / props.item.media_width > 1.85
  }
  return false
})

const mediaBoxStyle = computed(() => {
  if (!hasMedia.value || !hasKnownAspect.value) return undefined
  return { aspectRatio: `${props.item.media_width} / ${props.item.media_height}` }
})

function openExternal() {
  const safe = safeHttpUrl(props.item.url)
  if (safe) {
    window.open(safe, '_blank', 'noopener,noreferrer')
  }
}
</script>

<template>
  <article
    class="sp-card sp-card-surface sp-squircle group relative mb-4 break-inside-avoid overflow-hidden rounded-2xl"
    :class="selected && 'ring-2 ring-[var(--focus-ring)]'"
  >
    <!-- Primary native button trigger (no nested interactive controls) -->
    <button
      type="button"
      class="block w-full cursor-pointer text-left focus-visible:outline-offset-[-2px]"
      @click="emit('open', item)"
    >
      <!-- Full uncropped media preview with reserved aspect box to prevent CLS on load/404 -->
      <div
        v-if="hasMedia"
        class="relative w-full overflow-hidden bg-[var(--bg-subtle)]"
        :class="hasKnownAspect ? (isUltraTall ? 'max-h-[420px]' : '') : 'aspect-[16/10]'"
        :style="mediaBoxStyle"
      >
        <img
          v-if="!imgFailed"
          :src="resolveMediaUrl(item.thumb_url || item.media_url)"
          :alt="item.title || 'Saved reference preview'"
          :width="item.media_width || undefined"
          :height="item.media_height || undefined"
          draggable="false"
          loading="lazy"
          decoding="async"
          class="block h-full w-full select-none object-cover object-top"
          @error="imgFailed = true"
        />
        <div v-else class="flex h-full w-full items-center justify-center text-[var(--fg-muted)]">
          <KindIcon :name="item.kind" size="size-7 opacity-55" />
        </div>
      </div>

      <!-- Quiet placeholder when site has no preview image -->
      <div
        v-else
        class="flex h-28 w-full items-center justify-center bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
      >
        <KindIcon :name="item.kind" size="size-7 opacity-55" />
      </div>

      <!-- Quiet, clean footer (no permanent tag clutter) -->
      <div class="space-y-1.5 p-3.5">
        <h2
          class="line-clamp-2 break-words [overflow-wrap:anywhere] text-[14px] font-medium leading-[1.38] text-[var(--fg-primary)] text-pretty"
        >
          {{ item.title || item.domain }}
        </h2>

        <p
          v-if="item.user_note"
          class="line-clamp-2 flex items-start gap-1.5 text-[12.5px] leading-[1.45] text-[var(--fg-secondary)] text-pretty"
        >
          <SolarDocumentTextLinear
            aria-hidden="true"
            class="mt-[3px] size-3.5 shrink-0 text-[var(--fg-muted)]"
          />
          <span class="min-w-0 break-words [overflow-wrap:anywhere]">{{ item.user_note }}</span>
        </p>

        <div class="flex items-center gap-1.5 pt-0.5 text-[12px] text-[var(--fg-muted)]">
          <KindIcon :name="item.kind" size="size-3.5 shrink-0" />
          <span class="truncate">{{ item.domain || item.kind }}</span>
          <template v-if="showSpace && item.space_name">
            <span aria-hidden="true" class="opacity-45">·</span>
            <span class="max-w-[45%] shrink-0 truncate text-[var(--fg-secondary)]">{{
              item.space_name
            }}</span>
          </template>
        </div>
      </div>
    </button>

    <!-- Sibling floating icon-only controls: Copy left, Open source primary on right -->
    <div
      class="sp-card-actions absolute top-2.5 right-2.5 z-10 flex items-center gap-1 rounded-xl bg-[var(--bg-surface)]/92 p-1 backdrop-blur-md shadow-[var(--shadow-pill)]"
    >
      <IconButton
        :label="isCopied ? 'Copied' : `Copy ${item.ref_tag}`"
        size="sm"
        class="rounded-lg"
        @click="copyRef(item.ref_tag)"
      >
        <SolarCheckCircleBoldDuotone
          v-if="isCopied"
          aria-hidden="true"
          class="size-4 text-[var(--focus-ring)]"
        />
        <SolarCopyLinear v-else aria-hidden="true" class="size-4" />
      </IconButton>

      <IconButton
        v-if="safeHttpUrl(item.url)"
        label="Open link in new tab"
        size="sm"
        class="sp-active-pill rounded-lg"
        @click="openExternal"
      >
        <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
      </IconButton>
    </div>
  </article>
</template>
