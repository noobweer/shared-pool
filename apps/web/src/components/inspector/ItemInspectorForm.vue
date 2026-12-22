<script setup lang="ts">
import type { Item, Space } from '@shared-pool/api-client'
import { computed } from 'vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import SpaceSelect from '@/components/ui/SpaceSelect.vue'
import { resolveMediaUrl, safeHttpUrl } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'

const props = defineProps<{
  item: Item
  spaces: Space[]
  mobile?: boolean
  imgFailed: boolean
  tags: string[]
}>()

const title = defineModel<string>('title', { required: true })
const spaceId = defineModel<string>('spaceId', { required: true })
const userNote = defineModel<string>('userNote', { required: true })
const tagDraft = defineModel<string>('tagDraft', { required: true })

const emit = defineEmits<{
  zoom: [item: Item]
  imgError: []
  addTag: []
  removeTag: [tag: string]
}>()

const prefix = props.mobile ? 'mobile-inspector' : 'inspector'

const safeItemUrl = computed(() => safeHttpUrl(props.item.url))

function onTagKeydown(e: KeyboardEvent) {
  if (e.isComposing) return
  e.preventDefault()
  emit('addTag')
}

const imageAspectStyle = computed(() => {
  if (props.item.media_width > 0 && props.item.media_height > 0) {
    return { aspectRatio: `${props.item.media_width} / ${props.item.media_height}` }
  }
  return undefined
})
</script>

<template>
  <!-- Uncropped preview image (shrink-wrapped so no gray letterbox bars appear at any aspect ratio) -->
  <div v-if="(item.media_url || item.thumb_url) && !imgFailed" class="flex justify-center">
    <button
      type="button"
      :aria-label="mobile ? 'Zoom preview' : 'Open full-screen zoom viewer'"
      class="block max-w-full overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-subtle)]/35 focus-visible:outline-offset-2"
      :class="mobile ? '' : 'cursor-zoom-in'"
      @click="emit('zoom', item)"
    >
      <img
        :src="resolveMediaUrl(item.media_url || item.thumb_url)"
        :alt="item.title || 'Saved preview'"
        :width="item.media_width || undefined"
        :height="item.media_height || undefined"
        :style="imageAspectStyle"
        draggable="false"
        class="block h-auto w-auto max-w-full select-none"
        :class="mobile ? 'max-h-72' : 'max-h-80'"
        @error="emit('imgError')"
      />
    </button>
  </div>

  <div>
    <label
      :for="`${prefix}-title`"
      class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
    >
      Title
    </label>
    <input
      :id="`${prefix}-title`"
      v-model="title"
      type="text"
      class="sp-field w-full rounded-xl font-medium"
      :class="mobile ? 'h-11 px-3.5 text-[15px]' : 'h-10 px-3 text-[14px]'"
    />
  </div>

  <!-- Desktop: aligned 2-col Space Select & Source readout; Mobile: full-width Space Select -->
  <div v-if="!mobile" class="grid grid-cols-2 gap-3">
    <div>
      <label
        :for="`${prefix}-space`"
        class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
      >
        Space
      </label>
      <SpaceSelect :id="`${prefix}-space`" v-model="spaceId" :spaces="spaces" />
    </div>

    <div>
      <span class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"> Source </span>
      <div
        class="flex h-9 items-center gap-2 rounded-lg bg-[var(--bg-subtle)] px-3 text-[13px] text-[var(--fg-secondary)]"
      >
        <KindIcon :name="item.kind" size="size-4 shrink-0" />
        <span class="truncate">{{ item.domain || item.kind }}</span>
      </div>
    </div>
  </div>

  <div v-else>
    <label
      :for="`${prefix}-space`"
      class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
    >
      Space
    </label>
    <SpaceSelect :id="`${prefix}-space`" v-model="spaceId" :spaces="spaces" />
  </div>

  <div>
    <label
      :for="`${prefix}-note`"
      class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
    >
      Personal note
    </label>
    <textarea
      :id="`${prefix}-note`"
      v-model="userNote"
      rows="3"
      :placeholder="mobile ? 'Personal note…' : 'Why did you save this? (Russian or English)'"
      class="sp-field w-full resize-none rounded-xl py-2.5 leading-relaxed placeholder:text-[var(--fg-muted)]"
      :class="mobile ? 'px-3.5 text-[15px]' : 'px-3 text-[13.5px]'"
    />
  </div>

  <!-- Borderless soft tags with 24x24px WCAG delete targets -->
  <div>
    <label
      :for="`${prefix}-tag-input`"
      class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
    >
      Tags
    </label>
    <div class="flex flex-wrap items-center gap-2">
      <span
        v-for="tag in tags"
        :key="tag"
        class="inline-flex h-8 items-center gap-1 rounded-full bg-[var(--bg-subtle)] pr-1 pl-3 text-[13px] font-medium text-[var(--fg-primary)]"
      >
        <span>#{{ tag }}</span>
        <button
          type="button"
          :aria-label="`Remove tag ${tag}`"
          class="pressable flex size-6 cursor-pointer items-center justify-center rounded-full text-[var(--fg-muted)] hover:bg-[var(--danger-tint)] hover:text-[var(--danger)]"
          @click="emit('removeTag', tag)"
        >
          <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
        </button>
      </span>
      <input
        :id="`${prefix}-tag-input`"
        v-model="tagDraft"
        type="text"
        placeholder="+ add tag"
        class="h-8 w-28 rounded-full bg-transparent px-2.5 text-[var(--fg-primary)] placeholder:text-[var(--fg-muted)] hover:bg-[var(--bg-subtle)]"
        :class="mobile ? 'text-[14px]' : 'text-[13px]'"
        @keydown.enter="onTagKeydown"
        @keydown.,.prevent="emit('addTag')"
        @blur="emit('addTag')"
      />
    </div>
  </div>

  <div
    v-if="item.ai_summary && item.kind !== 'youtube'"
    class="rounded-xl bg-[var(--bg-subtle)] p-3 text-[13px] leading-relaxed text-[var(--fg-secondary)] text-pretty"
  >
    {{ item.ai_summary }}
  </div>

  <div v-if="safeItemUrl" class="truncate font-mono text-[12px] text-[var(--fg-muted)]">
    <a
      :href="safeItemUrl"
      target="_blank"
      rel="noopener noreferrer"
      :class="mobile ? 'underline' : 'hover:text-[var(--fg-primary)] hover:underline'"
    >
      {{ item.url }}
    </a>
  </div>
</template>
