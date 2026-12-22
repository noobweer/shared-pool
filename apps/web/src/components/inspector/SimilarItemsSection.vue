<script setup lang="ts">
import type { Item } from '@shared-pool/api-client'
import { computed, reactive, watch } from 'vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { resolveMediaUrl } from '@/lib/api'

export interface SimilarItemEntry {
  item: Item
  similarity: number
  is_near_duplicate?: boolean
}

const props = defineProps<{
  items: SimilarItemEntry[]
}>()

const emit = defineEmits<{
  select: [item: Item]
}>()

const failedIds = reactive<Record<string, boolean>>({})

const hasNearDuplicate = computed(() => props.items.some((entry) => entry.is_near_duplicate))

watch(
  () => props.items.map((e) => e.item.id).join(','),
  () => {
    for (const k of Object.keys(failedIds)) {
      delete failedIds[k]
    }
  },
)
</script>

<template>
  <section
    v-if="items.length > 0"
    aria-labelledby="similar-refs-heading"
    class="border-t border-[var(--border-hair)] pt-4"
  >
    <div class="mb-2.5 flex items-center justify-between gap-2">
      <h3 id="similar-refs-heading" class="text-[12px] font-medium text-[var(--fg-secondary)]">
        Similar references
      </h3>
      <div class="flex items-center gap-1.5">
        <span
          v-if="hasNearDuplicate"
          role="status"
          class="rounded bg-[var(--danger-tint)] px-1.5 py-0.5 text-[10px] font-medium text-[var(--danger)]"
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
          entry.is_near_duplicate ? 'border-[var(--danger)]/50' : 'border-[var(--border-hair)]'
        "
        :aria-label="`${entry.item.title || entry.item.domain}, ${Math.round(entry.similarity * 100)}% match${entry.is_near_duplicate ? ', possible duplicate' : ''}`"
        @click="emit('select', entry.item)"
      >
        <div class="relative aspect-square w-full overflow-hidden bg-[var(--bg-subtle)]">
          <img
            v-if="(entry.item.thumb_url || entry.item.media_url) && !failedIds[entry.item.id]"
            :src="resolveMediaUrl(entry.item.thumb_url || entry.item.media_url)"
            alt=""
            loading="lazy"
            class="size-full object-cover"
            @error="failedIds[entry.item.id] = true"
          />
          <div v-else class="flex size-full items-center justify-center text-[var(--fg-muted)]">
            <KindIcon :name="entry.item.kind" size="size-5" />
          </div>
          <span
            aria-hidden="true"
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
