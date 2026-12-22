<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { computed, reactive, watch } from 'vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { resolveMediaUrl } from '@/lib/api'

export interface SimilarItemEntry {
  item: Item
  similarity: number
}

const props = defineProps<{
  items: SimilarItemEntry[]
  sourceKind?: string
}>()

const emit = defineEmits<{
  select: [item: Item]
}>()

const failedIds = reactive<Record<string, boolean>>({})

const dupThreshold = computed(() => (props.sourceKind === 'image' ? 0.94 : 0.96))

const hasNearDuplicate = computed(() =>
  props.items.some((entry) => entry.similarity >= dupThreshold.value),
)

watch(
  () => props.items,
  () => {
    for (const k of Object.keys(failedIds)) {
      delete failedIds[k]
    }
  },
)
</script>

<template>
  <section v-if="items.length > 0" class="border-t border-[var(--border-hair)] pt-4">
    <div class="mb-2.5 flex items-center justify-between gap-2">
      <h3 class="text-[12px] font-medium text-[var(--fg-secondary)]">Similar references</h3>
      <div class="flex items-center gap-1.5">
        <span
          v-if="hasNearDuplicate"
          class="rounded bg-[var(--accent-tint)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--focus-ring)]"
        >
          Possible duplicate
        </span>
        <span class="font-mono text-[10.5px] text-[var(--fg-muted)] tabular-nums">{{
          items.length
        }}</span>
      </div>
    </div>
    <div class="grid grid-cols-3 gap-2">
      <button
        v-for="entry in items"
        :key="entry.item.id"
        type="button"
        class="pressable group flex cursor-pointer flex-col overflow-hidden rounded-xl border bg-[var(--bg-subtle)]/50 text-left hover:border-[var(--border-strong)] hover:bg-[var(--bg-hover)]"
        :class="
          entry.similarity >= dupThreshold
            ? 'border-[var(--focus-ring)]/50'
            : 'border-[var(--border-hair)]'
        "
        :title="`${entry.item.title || entry.item.domain} · ${Math.round(entry.similarity * 100)}% match${entry.similarity >= dupThreshold ? ' (possible duplicate)' : ''}`"
        @click="emit('select', entry.item)"
      >
        <div class="relative aspect-square w-full overflow-hidden bg-[var(--bg-subtle)]">
          <img
            v-if="(entry.item.thumb_url || entry.item.media_url) && !failedIds[entry.item.id]"
            :src="resolveMediaUrl(entry.item.thumb_url || entry.item.media_url)"
            :alt="entry.item.title || 'Similar reference'"
            loading="lazy"
            class="size-full object-cover"
            @error="failedIds[entry.item.id] = true"
          />
          <div v-else class="flex size-full items-center justify-center text-[var(--fg-muted)]">
            <KindIcon :name="entry.item.kind" size="size-5" />
          </div>
          <span
            class="absolute right-1 bottom-1 rounded bg-black/65 px-1 py-0.5 font-mono text-[9.5px] font-medium text-white tabular-nums backdrop-blur-xs"
          >
            {{ Math.round(entry.similarity * 100) }}%
          </span>
        </div>
        <div class="truncate px-1.5 py-1 text-[11px] font-medium text-[var(--fg-primary)]">
          {{ entry.item.title || entry.item.domain }}
        </div>
      </button>
    </div>
  </section>
</template>
