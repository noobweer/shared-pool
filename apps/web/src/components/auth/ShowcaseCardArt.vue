<script setup lang="ts">
import { useId } from 'vue'
import type { ShowcaseCard } from './showcaseData'

defineProps<{
  art: ShowcaseCard['art']
}>()

const ditherId = useId()
</script>

<template>
  <!-- Art 1: Split Auth (monochrome split form + dithered landscape) -->
  <div
    v-if="art === 'dither'"
    class="grid h-full w-full grid-cols-2 overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)]"
  >
    <div class="flex flex-col justify-center gap-1.5 px-2.5">
      <span class="h-1.5 w-7 rounded-full bg-[var(--fg-primary)]/75" />
      <span class="h-2 w-full rounded bg-[var(--bg-subtle)]" />
      <span class="h-2.5 w-full rounded bg-[var(--fg-primary)]/85" />
    </div>
    <svg
      class="h-full w-full"
      viewBox="0 0 96 104"
      preserveAspectRatio="xMidYMid slice"
      aria-hidden="true"
    >
      <defs>
        <pattern :id="ditherId" width="4" height="4" patternUnits="userSpaceOnUse">
          <rect width="1.5" height="1.5" fill="currentColor" opacity="0.28" />
          <rect x="2" y="2" width="1.5" height="1.5" fill="currentColor" opacity="0.18" />
        </pattern>
      </defs>
      <rect width="96" height="104" :fill="`url(#${ditherId})`" class="text-[var(--fg-primary)]" />
      <circle cx="68" cy="24" r="9" fill="currentColor" class="text-[var(--fg-primary)]/18" />
      <path
        d="M0 72 Q28 46 56 64 T96 54 L96 104 L0 104 Z"
        fill="currentColor"
        class="text-[var(--fg-primary)]/28"
      />
      <path
        d="M0 84 Q38 66 72 80 T96 74 L96 104 L0 104 Z"
        fill="currentColor"
        class="text-[var(--fg-primary)]/50"
      />
    </svg>
  </div>

  <!-- Art 2: Voice Aura (halftone soundwave + floating pill card) -->
  <div
    v-else-if="art === 'wave'"
    class="relative flex h-full w-full items-center justify-center overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-2"
  >
    <svg
      class="h-full w-full text-[var(--fg-primary)]/22"
      viewBox="0 0 120 76"
      fill="currentColor"
      aria-hidden="true"
    >
      <rect x="10" y="28" width="4" height="20" rx="2" />
      <rect x="20" y="20" width="4" height="36" rx="2" />
      <rect x="30" y="12" width="4" height="52" rx="2" />
      <rect x="40" y="18" width="4" height="40" rx="2" />
      <rect x="50" y="8" width="4" height="60" rx="2" />
      <rect x="60" y="14" width="4" height="48" rx="2" />
      <rect x="70" y="10" width="4" height="56" rx="2" />
      <rect x="80" y="20" width="4" height="36" rx="2" />
      <rect x="90" y="16" width="4" height="44" rx="2" />
      <rect x="100" y="26" width="4" height="24" rx="2" />
    </svg>
    <div
      class="absolute flex items-center gap-1.5 rounded-lg border border-[var(--border-strong)]/60 bg-[var(--bg-surface)] px-2.5 py-1.5 shadow-sm"
    >
      <span class="size-1.5 rounded-full bg-[var(--focus-ring)]" />
      <span class="h-1.5 w-10 rounded-full bg-[var(--fg-primary)]/70" />
    </div>
  </div>

  <!-- Art 3: Type Grid (clean typographic poster + bezier curve) -->
  <div
    v-else
    class="relative flex h-full w-full flex-col justify-between overflow-hidden rounded-xl border border-[var(--border-hair)] bg-[var(--bg-canvas)] p-2.5"
  >
    <span
      class="font-mono text-[17px] leading-none font-semibold tracking-tight text-[var(--fg-primary)]/80"
    >
      Aa
    </span>
    <svg
      class="h-8 w-full text-[var(--fg-primary)]"
      viewBox="0 0 120 34"
      fill="none"
      aria-hidden="true"
    >
      <path
        d="M6 26 C 34 4, 68 30, 114 8"
        stroke="currentColor"
        stroke-opacity="0.55"
        stroke-width="2"
        stroke-linecap="round"
      />
      <circle cx="6" cy="26" r="2.5" fill="currentColor" fill-opacity="0.7" />
      <circle cx="114" cy="8" r="2.5" fill="currentColor" fill-opacity="0.7" />
    </svg>
  </div>
</template>
