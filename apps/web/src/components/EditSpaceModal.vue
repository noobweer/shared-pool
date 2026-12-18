<script setup lang="ts">
import type { Space } from '@shared-pool/api-client'
import {
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogOverlay,
  AlertDialogPortal,
  AlertDialogRoot,
  AlertDialogTitle,
  DialogContent,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from 'reka-ui'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import KindIcon from '@/components/ui/KindIcon.vue'
import { api } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const props = defineProps<{
  space: Space | null
}>()

const emit = defineEmits<{
  close: []
  updated: [space: Space]
  deleted: [id: string]
}>()

const name = ref('')
const icon = ref('layers')
const saving = ref(false)
const deleting = ref(false)
const confirmDeleteOpen = ref(false)
const nameInputRef = ref<HTMLInputElement | null>(null)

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
  () => props.space,
  (sp) => {
    if (!sp) return
    name.value = sp.name
    icon.value = sp.icon || 'layers'
    confirmDeleteOpen.value = false
  },
  { immediate: true },
)

const isOpen = computed({
  get: () => props.space !== null,
  set: (v) => {
    if (!v) emit('close')
  },
})

const isDirty = computed(() => {
  if (!props.space) return false
  return name.value.trim() !== props.space.name || icon.value !== (props.space.icon || 'layers')
})

function onOpenAutoFocus(e: Event) {
  e.preventDefault()
  nameInputRef.value?.focus()
}

async function submit() {
  if (!props.space || !name.value.trim()) return
  if (!isDirty.value) {
    emit('close')
    return
  }
  saving.value = true
  try {
    const { data, error } = await api.PATCH('/api/v1/spaces/{id}', {
      params: { path: { id: props.space.id } },
      body: {
        name: name.value.trim(),
        icon: icon.value,
      },
    })
    if (error || !data) {
      toast.error('Failed to update space')
      return
    }
    emit('updated', data.space)
    emit('close')
    toast.success(`Updated "${data.space.name}"`)
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!props.space || props.space.is_inbox) return
  deleting.value = true
  const targetId = props.space.id
  const targetName = props.space.name
  try {
    const { error } = await api.DELETE('/api/v1/spaces/{id}', {
      params: { path: { id: targetId } },
    })
    confirmDeleteOpen.value = false
    if (error) {
      toast.error('Failed to delete space')
      return
    }
    emit('deleted', targetId)
    emit('close')
    toast.success(`Deleted "${targetName}"`)
  } finally {
    deleting.value = false
  }
}
</script>

<template>
  <DialogRoot v-model:open="isOpen">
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
          <DialogTitle class="text-[15px] font-semibold">Edit Space</DialogTitle>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('close')">
            <SolarCloseCircleLinear aria-hidden="true" class="size-4" />
          </IconButton>
        </div>

        <form v-if="space" class="space-y-4" @submit.prevent="submit">
          <div>
            <label
              for="edit-space-name"
              class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
            >
              Name
            </label>
            <input
              id="edit-space-name"
              ref="nameInputRef"
              v-model="name"
              type="text"
              required
              maxlength="80"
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

          <div
            class="flex items-center justify-between gap-2 border-t border-[var(--border-hair)] pt-4"
          >
            <button
              v-if="!space.is_inbox"
              type="button"
              :disabled="deleting"
              class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-2.5 text-[12.5px] font-medium text-[var(--fg-muted)] hover:bg-[var(--danger-tint)] hover:text-[var(--danger)]"
              @click="confirmDeleteOpen = true"
            >
              <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
              <span>Delete space</span>
            </button>
            <span v-else class="text-[11.5px] text-[var(--fg-muted)]">Default inbox</span>

            <button
              type="submit"
              :disabled="saving || !name.trim()"
              class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
            >
              {{ saving ? 'Saving…' : 'Save' }}
            </button>
          </div>
        </form>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>

  <!-- Safe confirmation before cascading space delete -->
  <AlertDialogRoot v-model:open="confirmDeleteOpen">
    <AlertDialogPortal>
      <AlertDialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-popover)] bg-black/45 backdrop-blur-[1px]"
      />
      <AlertDialogContent
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-popover)] w-[calc(100vw-32px)] max-w-[380px] -translate-x-1/2 -translate-y-1/2 rounded-2xl p-5"
      >
        <AlertDialogTitle class="text-[16px] font-semibold text-balance">
          Delete "{{ space?.name }}"?
        </AlertDialogTitle>
        <AlertDialogDescription class="mt-1.5 text-[13.5px] text-[var(--fg-secondary)] text-pretty">
          <template v-if="space && space.item_count > 0">
            This permanently deletes this space, its canvas sections, and all
            <strong class="font-semibold text-[var(--fg-primary)]"
              >{{ space.item_count }} saved item(s)</strong
            >
            inside it.
          </template>
          <template v-else>
            This permanently deletes this space and any canvas sections inside it.
          </template>
        </AlertDialogDescription>
        <div class="mt-5 flex justify-end gap-2">
          <AlertDialogCancel
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
          >
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            :disabled="deleting"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--danger-solid)] px-4 text-[13px] font-medium text-white disabled:opacity-50"
            @click="confirmDelete"
          >
            {{ deleting ? 'Deleting…' : 'Delete space' }}
          </AlertDialogAction>
        </div>
      </AlertDialogContent>
    </AlertDialogPortal>
  </AlertDialogRoot>
</template>
