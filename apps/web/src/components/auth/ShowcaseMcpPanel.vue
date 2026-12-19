<script setup lang="ts">
import type { ShowcaseCard } from './showcaseData'

defineProps<{
  card: ShowcaseCard
  visible: boolean
}>()
</script>

<template>
  <div
    class="sp-stage-layer absolute top-[70px] right-0 flex h-[242px] w-[312px] flex-col justify-between rounded-2xl border border-[var(--border-hair)] bg-[var(--bg-canvas)]/95 p-4.5 shadow-[var(--shadow-card)] backdrop-blur-sm"
    :class="
      visible
        ? 'pointer-events-auto translate-x-0 opacity-100'
        : 'pointer-events-none translate-x-3 opacity-0'
    "
    :aria-hidden="!visible"
  >
    <span
      aria-hidden="true"
      class="pointer-events-none absolute top-[92px] -left-9 h-px w-9 border-t border-dashed border-[var(--border-strong)]"
    />

    <div class="space-y-3.5">
      <div class="flex items-center justify-between gap-2">
        <span class="font-mono text-[11.5px] font-medium text-[var(--fg-primary)]">
          get_item("{{ card.refTag }}")
        </span>
        <span class="size-1.5 rounded-full bg-[var(--fg-primary)]/70" aria-hidden="true" />
      </div>

      <div class="space-y-1">
        <p class="text-[14.5px] font-semibold tracking-tight text-[var(--fg-primary)]">
          {{ card.title }}
        </p>
        <p class="text-[12px] text-[var(--fg-secondary)]">
          {{ card.meta }}
        </p>
      </div>

      <div class="flex flex-wrap gap-1.5 pt-0.5">
        <span
          v-for="tag in card.tags"
          :key="tag"
          class="rounded-full bg-[var(--bg-subtle)] px-2.5 py-0.5 font-mono text-[10.5px] text-[var(--fg-secondary)]"
        >
          #{{ tag }}
        </span>
      </div>
    </div>

    <div
      class="flex items-center justify-between border-t border-[var(--border-hair)] pt-3 font-mono text-[10.5px] text-[var(--fg-muted)]"
    >
      <span>Streamable HTTP</span>
      <span>200 OK</span>
    </div>
  </div>
</template>

<style scoped>
.sp-stage-layer {
  @media (prefers-reduced-motion: no-preference) {
    transition:
      opacity 260ms var(--ease-out),
      transform 320ms var(--ease-out);
  }
}
</style>
