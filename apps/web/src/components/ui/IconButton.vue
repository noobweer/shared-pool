<script setup lang="ts">
import { TooltipContent, TooltipPortal, TooltipRoot, TooltipTrigger } from 'reka-ui'
import { useCanHover } from '@/composables/useCanHover'
import { cn } from '@/lib/cn'

defineProps<{
  label: string
  shortcut?: string
  active?: boolean
  danger?: boolean
  disabled?: boolean
  size?: 'sm' | 'md'
  class?: string
}>()

defineEmits<{
  click: [e: MouseEvent]
}>()

// Only mount tooltips on true hover-capable fine pointers (no sticky touch tooltips on mobile)
const canHover = useCanHover()
</script>

<template>
  <TooltipRoot v-if="canHover" disable-closing-trigger>
    <TooltipTrigger as-child>
      <button
        type="button"
        :aria-label="label"
        :disabled="disabled"
        :class="
          cn(
            'pressable inline-flex items-center justify-center rounded-lg text-[var(--fg-secondary)] select-none cursor-pointer disabled:pointer-events-none disabled:opacity-45',
            size === 'sm' ? 'size-8' : 'size-9',
            active && 'bg-[var(--bg-subtle)] text-[var(--fg-primary)]',
            !active && !danger && 'hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]',
            danger && 'hover:bg-[var(--danger-tint)] hover:text-[var(--danger)]',
            $props.class,
          )
        "
        @click="$emit('click', $event)"
      >
        <slot />
      </button>
    </TooltipTrigger>
    <TooltipPortal v-if="!disabled">
      <TooltipContent
        :side-offset="6"
        class="sp-tooltip z-[var(--z-popover)] flex items-center gap-1.5 rounded-lg px-2.5 py-1.5 text-[12px] font-medium shadow-md select-none"
      >
        <span>{{ label }}</span>
        <kbd v-if="shortcut" class="font-mono text-[11px] opacity-75 tabular-nums">
          {{ shortcut }}
        </kbd>
      </TooltipContent>
    </TooltipPortal>
  </TooltipRoot>

  <button
    v-else
    type="button"
    :aria-label="label"
    :disabled="disabled"
    :class="
      cn(
        'pressable inline-flex items-center justify-center rounded-lg text-[var(--fg-secondary)] select-none cursor-pointer disabled:pointer-events-none disabled:opacity-45',
        size === 'sm' ? 'size-8' : 'size-9',
        active && 'bg-[var(--bg-subtle)] text-[var(--fg-primary)]',
        danger && 'active:bg-[var(--danger-tint)] active:text-[var(--danger)]',
        $props.class,
      )
    "
    @click="$emit('click', $event)"
  >
    <slot />
  </button>
</template>
