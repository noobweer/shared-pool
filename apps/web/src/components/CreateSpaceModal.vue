<script setup lang="ts">
import type { Space } from '@shared-pool/api-client'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { api } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'

const props = defineProps<{
  open: boolean
}>()

const emit = defineEmits<{
  'update:open': [v: boolean]
  created: [space: Space]
}>()

const name = ref('')
const nameInputRef = ref<HTMLInputElement | null>(null)

function onOpenAutoFocus(e: Event) {
  e.preventDefault()
  nameInputRef.value?.focus()
}
const icon = ref('layers')
const loading = ref(false)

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

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      name.value = ''
      icon.value = 'layers'
    }
  },
)

async function submit() {
  if (!name.value.trim()) return
  loading.value = true
  try {
    const { data, error } = await api.POST('/api/v1/spaces', {
      body: { name: name.value.trim(), icon: icon.value },
    })
    if (error || !data) {
      toast.error('Failed to create space')
      return
    }
    emit('created', data.space)
    emit('update:open', false)
    toast.success(`Created ${data.space.name}`)
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <DialogRoot :open="open" @update:open="emit('update:open', $event)">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-modal)] bg-black/35 backdrop-blur-[1px]"
      />
      <DialogContent
        tabindex="-1"
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-modal)] max-h-[90dvh] w-[calc(100vw-24px)] max-w-[380px] -translate-x-1/2 -translate-y-1/2 overflow-y-auto overscroll-contain rounded-2xl p-5 focus:outline-none"
        @open-auto-focus="onOpenAutoFocus"
      >
        <div class="mb-4 flex items-center justify-between">
          <DialogTitle class="text-[15px] font-semibold">New Space</DialogTitle>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('update:open', false)">
            <SolarCloseCircleLinear class="size-4" />
          </IconButton>
        </div>

        <form class="space-y-4" @submit.prevent="submit">
          <div>
            <label
              for="new-space-name"
              class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
            >
              Name
            </label>
            <input
              id="new-space-name"
              ref="nameInputRef"
              v-model="name"
              type="text"
              required
              maxlength="80"
              autofocus
              placeholder="e.g. Shaders & Motion"
              class="sp-field h-10 w-full rounded-xl px-3.5 text-[13.5px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div>
            <span class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]">
              Icon
            </span>
            <div class="grid grid-cols-8 gap-1.5">
              <button
                v-for="ic in iconOptions"
                :key="ic"
                type="button"
                :aria-label="ic"
                :aria-pressed="icon === ic"
                class="pressable flex aspect-square w-full cursor-pointer items-center justify-center rounded-lg"
                :class="
                  icon === ic
                    ? 'sp-active-pill'
                    : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)]'
                "
                @click="icon = ic"
              >
                <KindIcon :name="ic" :active="icon === ic" size="size-4" />
              </button>
            </div>
          </div>

          <div class="flex justify-end pt-1">
            <button
              type="submit"
              :disabled="loading || !name.trim()"
              class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
            >
              {{ loading ? 'Creating…' : 'Create space' }}
            </button>
          </div>
        </form>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
