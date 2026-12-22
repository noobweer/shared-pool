<script setup lang="ts">
import type { Space } from '@shared-pool/api-client'
import {
  SelectContent,
  SelectItem,
  SelectItemIndicator,
  SelectItemText,
  SelectPortal,
  SelectRoot,
  SelectTrigger,
  SelectValue,
  SelectViewport,
} from 'reka-ui'
import KindIcon from '@/components/ui/KindIcon.vue'
import SolarAltArrowDownLinear from '~icons/solar/alt-arrow-down-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'

defineProps<{
  id?: string
  ariaLabel?: string
  modelValue: string
  spaces: Space[]
}>()

const emit = defineEmits<{
  'update:modelValue': [val: string]
}>()
</script>

<template>
  <SelectRoot
    :model-value="modelValue"
    @update:model-value="emit('update:modelValue', String($event))"
  >
    <SelectTrigger
      :id="id"
      :aria-label="ariaLabel"
      class="sp-field flex h-9 w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-3 text-[13px] font-medium text-[var(--fg-primary)]"
    >
      <SelectValue class="truncate" placeholder="Select space" />
      <SolarAltArrowDownLinear aria-hidden="true" class="size-4 shrink-0 text-[var(--fg-muted)]" />
    </SelectTrigger>

    <SelectPortal>
      <SelectContent
        position="popper"
        :side-offset="6"
        class="sp-overlay sp-pop-content z-[var(--z-popover)] min-w-[var(--reka-select-trigger-width)] overflow-hidden rounded-xl p-1"
      >
        <SelectViewport class="max-h-72 overflow-y-auto">
          <SelectItem
            v-for="sp in spaces"
            :key="sp.id"
            :value="sp.id"
            class="flex h-9 cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 text-[13px] text-[var(--fg-primary)] outline-none data-[highlighted]:bg-[var(--bg-hover)]"
          >
            <span class="flex min-w-0 items-center gap-2">
              <KindIcon :name="sp.icon" size="size-4 shrink-0 text-[var(--fg-secondary)]" />
              <SelectItemText class="truncate">{{ sp.name }}</SelectItemText>
            </span>
            <SelectItemIndicator>
              <SolarCheckCircleBoldDuotone
                aria-hidden="true"
                class="size-4 text-[var(--focus-ring)]"
              />
            </SelectItemIndicator>
          </SelectItem>
        </SelectViewport>
      </SelectContent>
    </SelectPortal>
  </SelectRoot>
</template>
