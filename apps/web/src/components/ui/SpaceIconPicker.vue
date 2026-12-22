<script setup lang="ts">
import KindIcon from '@/components/ui/KindIcon.vue'

const iconOptions = [
  'layers',
  'smartphone',
  'monitor',
  'bookmark',
  'code',
  'folder',
  'star',
  'image',
]

const model = defineModel<string>({ default: 'layers' })
</script>

<template>
  <div class="grid grid-cols-8 gap-1.5">
    <button
      v-for="ic in iconOptions"
      :key="ic"
      type="button"
      :aria-label="ic"
      :aria-pressed="model === ic"
      class="pressable flex aspect-square w-full cursor-pointer items-center justify-center rounded-lg"
      :class="
        model === ic
          ? 'sp-active-pill'
          : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)]'
      "
      @click="model = ic"
    >
      <KindIcon :name="ic" :active="model === ic" size="size-4" />
    </button>
  </div>
</template>
