<script setup lang="ts">
import type { Section } from '@shared-pool/api-client'
import { nextTick, ref, watch } from 'vue'
import type { SectionRect } from '@/components/canvas/canvasMath'
import IconButton from '@/components/ui/IconButton.vue'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarPenLinear from '~icons/solar/pen-linear'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const props = defineProps<{
  section: Section
  rect: SectionRect
  editing: boolean
  copied: boolean
}>()

const titleDraft = defineModel<string>('titleDraft', { default: '' })

const emit = defineEmits<{
  dragStart: [e: PointerEvent]
  resizeStart: [e: PointerEvent]
  startRename: []
  commitRename: []
  cancelRename: []
  copyRef: []
  delete: []
}>()

const inputRef = ref<HTMLInputElement | null>(null)

watch(
  () => props.editing,
  (isEditing) => {
    if (isEditing) {
      nextTick(() => {
        inputRef.value?.focus()
        inputRef.value?.select()
      })
    }
  },
)

const sectionColorClasses: Record<string, string> = {
  neutral: 'bg-[var(--bg-subtle)]',
  blue: 'bg-sky-500/[0.06]',
  emerald: 'bg-emerald-500/[0.06]',
  amber: 'bg-amber-500/[0.07]',
  violet: 'bg-violet-500/[0.06]',
}
</script>

<template>
  <div
    class="group/sec absolute rounded-2xl"
    :class="sectionColorClasses[section.color] ?? sectionColorClasses.neutral"
    :style="{
      left: `${rect.x}px`,
      top: `${rect.y}px`,
      width: `${rect.width}px`,
      height: `${rect.height}px`,
      boxShadow: `0 0 0 calc(1px * var(--inv-zoom, 1)) var(--border-strong)`,
    }"
  >
    <div
      class="flex h-10 cursor-grab items-center justify-between gap-2 px-3 active:cursor-grabbing"
      @pointerdown="emit('dragStart', $event)"
    >
      <div class="flex min-w-0 items-center gap-2">
        <input
          v-if="editing"
          ref="inputRef"
          v-model="titleDraft"
          type="text"
          aria-label="Section title"
          class="h-7 select-text rounded-md bg-[var(--bg-surface)] px-2 text-[13px] font-semibold text-[var(--fg-primary)]"
          @keydown.enter="
            (e: KeyboardEvent) => {
              if (!e.isComposing) emit('commitRename')
            }
          "
          @keydown.esc.stop="emit('cancelRename')"
          @blur="emit('commitRename')"
        />
        <span
          v-else
          class="cursor-text truncate text-[13px] font-semibold text-[var(--fg-primary)]"
          title="Double-click to rename section"
          @dblclick.stop="emit('startRename')"
        >
          {{ section.title }}
        </span>
      </div>

      <div
        class="sp-sec-actions flex items-center gap-0.5 opacity-0 transition-opacity duration-150 group-hover/sec:opacity-100 focus-within:opacity-100"
      >
        <IconButton label="Rename section" size="sm" @click="emit('startRename')">
          <SolarPenLinear aria-hidden="true" class="size-4" />
        </IconButton>

        <IconButton
          :label="copied ? 'Copied' : `Copy ${section.ref_tag}`"
          size="sm"
          @click="emit('copyRef')"
        >
          <SolarCheckCircleBoldDuotone
            v-if="copied"
            aria-hidden="true"
            class="size-4 text-[var(--focus-ring)]"
          />
          <SolarCopyLinear v-else aria-hidden="true" class="size-4" />
        </IconButton>

        <IconButton label="Delete section" size="sm" danger @click="emit('delete')">
          <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
        </IconButton>
      </div>
    </div>

    <!-- Bottom-right resize grip (zoom-compensated hit target & indicator) -->
    <div
      role="presentation"
      class="sp-sec-actions absolute right-0 bottom-0 cursor-nwse-resize rounded-br-2xl opacity-0 transition-opacity group-hover/sec:opacity-100"
      :style="{
        width: 'calc(24px * var(--inv-zoom, 1))',
        height: 'calc(24px * var(--inv-zoom, 1))',
      }"
      @pointerdown="emit('resizeStart', $event)"
    >
      <div
        class="absolute rounded-br border-[var(--fg-muted)]"
        :style="{
          right: 'calc(6px * var(--inv-zoom, 1))',
          bottom: 'calc(6px * var(--inv-zoom, 1))',
          width: 'calc(8px * var(--inv-zoom, 1))',
          height: 'calc(8px * var(--inv-zoom, 1))',
          borderRightWidth: 'calc(2px * var(--inv-zoom, 1))',
          borderBottomWidth: 'calc(2px * var(--inv-zoom, 1))',
        }"
      />
    </div>
  </div>
</template>
