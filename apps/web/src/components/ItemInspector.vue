<script setup lang="ts">
import type { Item, Space } from '@shared-pool/api-client'
import { useMediaQuery } from '@vueuse/core'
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
import { DrawerContent, DrawerOverlay, DrawerPortal, DrawerRoot, DrawerTitle } from 'vaul-vue'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import ItemInspectorForm from '@/components/inspector/ItemInspectorForm.vue'
import IconButton from '@/components/ui/IconButton.vue'
import { useCopyTag } from '@/composables/useCopyTag'
import { api } from '@/lib/api'
import { useAppStore } from '@/stores/app'
import SolarArrowRightUpLinear from '~icons/solar/arrow-right-up-linear'
import SolarCheckCircleBoldDuotone from '~icons/solar/check-circle-bold-duotone'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarFullScreenLinear from '~icons/solar/full-screen-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const props = defineProps<{
  item: Item | null
  spaces: Space[]
}>()

const emit = defineEmits<{
  close: []
  updated: [item: Item]
  deleted: [id: string]
  zoom: [item: Item]
}>()

const isDesktop = useMediaQuery('(min-width: 768px)')
const canHover = useMediaQuery('(hover: hover) and (pointer: fine)')
const app = useAppStore()
const { activeCopiedRef, copyRef } = useCopyTag()

const title = ref('')
const userNote = ref('')
const spaceId = ref('')
const tags = ref<string[]>([])
const tagDraft = ref('')
const saving = ref(false)
const deleting = ref(false)
const imgFailed = ref(false)
const confirmDeleteOpen = ref(false)
let loadedItemId: string | null = null

function preventWhenSubOverlay(e: Event) {
  if (app.lightboxItem || confirmDeleteOpen.value) {
    e.preventDefault()
  }
}

function onCloseAutoFocus(e: Event) {
  if (!canHover.value) {
    e.preventDefault()
  }
}

const isDirty = computed(() => {
  if (!props.item) return false
  return (
    title.value !== props.item.title ||
    userNote.value !== props.item.user_note ||
    spaceId.value !== props.item.space_id ||
    tags.value.join(',') !== (props.item.tags ?? []).join(',') ||
    tagDraft.value.trim() !== ''
  )
})

watch(
  () => props.item,
  (it) => {
    if (!it) {
      loadedItemId = null
      imgFailed.value = false
      return
    }
    if (it.id === loadedItemId && isDirty.value) return
    loadedItemId = it.id
    imgFailed.value = false
    title.value = it.title
    userNote.value = it.user_note
    spaceId.value = it.space_id
    tags.value = [...(it.tags ?? [])]
    tagDraft.value = ''
  },
  { immediate: true },
)

const isOpen = computed({
  get: () => props.item !== null,
  set: (v) => {
    if (!v) emit('close')
  },
})

function addTagFromDraft() {
  const clean = tagDraft.value.trim().toLowerCase().replace(/^#/, '')
  if (clean && !tags.value.includes(clean)) {
    tags.value.push(clean)
  }
  tagDraft.value = ''
}

function removeTag(tag: string) {
  tags.value = tags.value.filter((t) => t !== tag)
}

async function saveChanges() {
  if (!props.item) return
  if (tagDraft.value.trim()) addTagFromDraft()
  if (!isDirty.value) return
  saving.value = true
  try {
    const body: {
      title?: string
      user_note?: string
      space_id?: string
      tags?: string[]
    } = {}
    const trimmedTitle = title.value.trim()
    if (trimmedTitle !== props.item.title) body.title = trimmedTitle
    if (userNote.value !== props.item.user_note) body.user_note = userNote.value
    if (spaceId.value !== props.item.space_id) body.space_id = spaceId.value
    if (tags.value.join(',') !== (props.item.tags ?? []).join(',')) body.tags = tags.value

    const { data, error } = await api.PATCH('/api/v1/items/{id}', {
      params: { path: { id: props.item.id } },
      body,
    })
    if (error || !data) {
      toast.error('Failed to save changes')
      return
    }
    title.value = data.item.title
    userNote.value = data.item.user_note
    spaceId.value = data.item.space_id
    tags.value = [...(data.item.tags ?? [])]
    emit('updated', data.item)
    toast.success('Saved', { duration: 1400 })
  } catch {
    toast.error('Network error while saving')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!props.item || deleting.value) return
  deleting.value = true
  const id = props.item.id
  try {
    const { error } = await api.DELETE('/api/v1/items/{id}', {
      params: { path: { id } },
    })
    confirmDeleteOpen.value = false
    if (error) {
      toast.error('Failed to delete item')
      return
    }
    emit('deleted', id)
    emit('close')
    toast.success('Deleted')
  } catch {
    toast.error('Network error while deleting')
  } finally {
    deleting.value = false
  }
}

async function triggerReEnrich() {
  if (!props.item) return
  const { error } = await api.POST('/api/v1/items/{id}/enrich', {
    params: { path: { id: props.item.id } },
  })
  if (error) {
    toast.error('Failed to queue AI enrichment')
    return
  }
  toast.success('Queued for Gemini AI tagging')
}
</script>

<template>
  <!-- Desktop Right Drawer -->
  <DialogRoot v-if="isDesktop" v-model:open="isOpen">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-drawer)] bg-black/25 backdrop-blur-[1px]"
      />
      <DialogContent
        tabindex="-1"
        class="sp-overlay sp-drawer-right fixed inset-y-3 right-3 z-[var(--z-drawer)] flex w-[420px] max-w-[calc(100vw-24px)] flex-col overflow-hidden rounded-2xl focus:outline-none"
        @open-auto-focus.prevent="($event.currentTarget as HTMLElement)?.focus()"
        @close-auto-focus="onCloseAutoFocus"
        @pointer-down-outside="preventWhenSubOverlay"
        @interact-outside="preventWhenSubOverlay"
        @escape-key-down="preventWhenSubOverlay"
      >
        <DialogTitle class="sr-only">Item details</DialogTitle>

        <template v-if="item">
          <div
            class="flex items-center justify-between gap-2 border-b border-[var(--border-hair)] px-4 py-3"
          >
            <div class="flex min-w-0 items-center gap-1.5">
              <a
                v-if="item.url"
                :href="item.url"
                target="_blank"
                rel="noopener noreferrer"
                class="pressable sp-active-pill inline-flex h-8 shrink-0 items-center gap-1.5 rounded-lg px-3 text-[13px] font-medium"
              >
                <span>Open</span>
                <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
              </a>

              <button
                v-else-if="item.media_url"
                type="button"
                class="pressable sp-active-pill inline-flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg px-3 text-[13px] font-medium"
                @click="emit('zoom', item)"
              >
                <SolarFullScreenLinear aria-hidden="true" class="size-4" />
                <span>Zoom</span>
              </button>

              <button
                type="button"
                :aria-label="`Copy reference tag ${item.ref_tag}`"
                class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--bg-subtle)] px-2.5 font-mono text-[11.5px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
                @click="copyRef(item.ref_tag)"
              >
                <SolarCheckCircleBoldDuotone
                  v-if="activeCopiedRef === item.ref_tag"
                  aria-hidden="true"
                  class="size-3.5 text-[var(--focus-ring)]"
                />
                <SolarCopyLinear v-else aria-hidden="true" class="size-3.5" />
                <span>{{ item.ref_tag }}</span>
              </button>
            </div>

            <div class="flex shrink-0 items-center gap-1">
              <IconButton
                v-if="item.url && item.media_url"
                label="Zoom image"
                size="sm"
                @click="emit('zoom', item)"
              >
                <SolarFullScreenLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
              <IconButton label="Re-run AI tagging" size="sm" @click="triggerReEnrich">
                <SolarStarsMinimalisticLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
              <IconButton label="Close inspector" shortcut="Esc" size="sm" @click="emit('close')">
                <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
            </div>
          </div>

          <div class="flex-1 space-y-5 overflow-y-auto overscroll-contain p-4">
            <ItemInspectorForm
              v-model:title="title"
              v-model:space-id="spaceId"
              v-model:user-note="userNote"
              v-model:tag-draft="tagDraft"
              :item="item"
              :spaces="spaces"
              :img-failed="imgFailed"
              :tags="tags"
              @zoom="emit('zoom', $event)"
              @img-error="imgFailed = true"
              @add-tag="addTagFromDraft"
              @remove-tag="removeTag"
            />
          </div>

          <div
            class="flex items-center justify-between gap-2 border-t border-[var(--border-hair)] px-4 py-3"
          >
            <button
              type="button"
              class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-2.5 text-[12.5px] font-medium text-[var(--fg-muted)] hover:bg-[var(--danger-tint)] hover:text-[var(--danger)]"
              @click="confirmDeleteOpen = true"
            >
              <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
              <span>Delete</span>
            </button>

            <button
              v-if="isDirty"
              type="button"
              :disabled="saving"
              class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
              @click="saveChanges"
            >
              {{ saving ? 'Saving…' : 'Save changes' }}
            </button>
          </div>
        </template>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>

  <!-- Mobile Swipeable Bottom Sheet (vaul-vue) -->
  <DrawerRoot v-else v-model:open="isOpen" :dismissible="!app.lightboxItem && !confirmDeleteOpen">
    <DrawerPortal>
      <DrawerOverlay class="fixed inset-0 z-[var(--z-drawer)] bg-black/40" />
      <DrawerContent
        class="sp-overlay fixed inset-x-0 bottom-0 z-[var(--z-drawer)] flex max-h-[88dvh] flex-col rounded-t-2xl pb-[env(safe-area-inset-bottom)] focus:outline-none"
        @close-auto-focus="onCloseAutoFocus"
        @pointer-down-outside="preventWhenSubOverlay"
        @interact-outside="preventWhenSubOverlay"
        @escape-key-down="preventWhenSubOverlay"
      >
        <DrawerTitle class="sr-only">Item details</DrawerTitle>
        <div class="mx-auto mt-3 mb-2 h-1 w-10 shrink-0 rounded-full bg-[var(--border-strong)]" />

        <template v-if="item">
          <div
            class="flex items-center justify-between gap-2 border-b border-[var(--border-hair)] px-3.5 pt-1 pb-3"
          >
            <div class="flex min-w-0 items-center gap-1.5">
              <a
                v-if="item.url"
                :href="item.url"
                target="_blank"
                rel="noopener noreferrer"
                class="pressable sp-active-pill inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl px-3 text-[13.5px] font-medium"
              >
                <span>Open</span>
                <SolarArrowRightUpLinear aria-hidden="true" class="size-4" />
              </a>

              <button
                v-else-if="item.media_url"
                type="button"
                class="pressable sp-active-pill inline-flex h-9 shrink-0 items-center gap-1.5 rounded-xl px-3 text-[13.5px] font-medium"
                @click="emit('zoom', item)"
              >
                <SolarFullScreenLinear aria-hidden="true" class="size-4" />
                <span>Zoom</span>
              </button>

              <button
                type="button"
                :aria-label="`Copy reference tag ${item.ref_tag}`"
                class="pressable flex h-9 min-w-0 items-center gap-1.5 rounded-xl bg-[var(--bg-subtle)] px-2 font-mono text-[11.5px] text-[var(--fg-secondary)]"
                @click="copyRef(item.ref_tag)"
              >
                <SolarCheckCircleBoldDuotone
                  v-if="activeCopiedRef === item.ref_tag"
                  aria-hidden="true"
                  class="size-3.5 shrink-0 text-[var(--focus-ring)]"
                />
                <SolarCopyLinear v-else aria-hidden="true" class="size-3.5 shrink-0" />
                <span class="truncate">{{ item.ref_tag }}</span>
              </button>
            </div>

            <div class="flex shrink-0 items-center gap-0.5">
              <IconButton
                v-if="item.url && item.media_url"
                label="Zoom image"
                @click="emit('zoom', item)"
              >
                <SolarFullScreenLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
              <IconButton label="Re-run AI tagging" @click="triggerReEnrich">
                <SolarStarsMinimalisticLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
              <IconButton label="Close" @click="emit('close')">
                <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
              </IconButton>
            </div>
          </div>

          <div class="flex-1 space-y-4 overflow-y-auto overscroll-contain px-4 pt-4 pb-6">
            <ItemInspectorForm
              v-model:title="title"
              v-model:space-id="spaceId"
              v-model:user-note="userNote"
              v-model:tag-draft="tagDraft"
              :item="item"
              :spaces="spaces"
              :img-failed="imgFailed"
              :tags="tags"
              mobile
              @zoom="emit('zoom', $event)"
              @img-error="imgFailed = true"
              @add-tag="addTagFromDraft"
              @remove-tag="removeTag"
            />

            <button
              v-if="isDirty"
              type="button"
              :disabled="saving"
              class="pressable sp-active-pill h-11 w-full rounded-xl text-[14px] font-medium disabled:opacity-50"
              @click="saveChanges"
            >
              {{ saving ? 'Saving…' : 'Save changes' }}
            </button>

            <div class="border-t border-[var(--border-hair)] pt-4">
              <button
                type="button"
                class="pressable flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-[var(--bg-subtle)] text-[13.5px] font-medium text-[var(--danger)]"
                @click="confirmDeleteOpen = true"
              >
                <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
                <span>Delete reference</span>
              </button>
            </div>
          </div>
        </template>
      </DrawerContent>
    </DrawerPortal>
  </DrawerRoot>

  <!-- Destructive Delete Confirmation -->
  <AlertDialogRoot v-model:open="confirmDeleteOpen">
    <AlertDialogPortal>
      <AlertDialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-popover)] bg-black/45 backdrop-blur-[1px]"
      />
      <AlertDialogContent
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-popover)] w-[calc(100vw-32px)] max-w-[380px] -translate-x-1/2 -translate-y-1/2 rounded-2xl p-5"
      >
        <AlertDialogTitle class="text-[16px] font-semibold text-balance">
          Delete this reference?
        </AlertDialogTitle>
        <AlertDialogDescription class="mt-1.5 text-[13.5px] text-[var(--fg-secondary)] text-pretty">
          This permanently removes the item and its cached preview from your pool.
        </AlertDialogDescription>
        <div class="mt-5 flex justify-end gap-2">
          <AlertDialogCancel
            :disabled="deleting"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)] disabled:opacity-50"
          >
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            :disabled="deleting"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--danger-solid)] px-4 text-[13px] font-medium text-white disabled:opacity-50"
            @click="confirmDelete"
          >
            {{ deleting ? 'Deleting…' : 'Delete' }}
          </AlertDialogAction>
        </div>
      </AlertDialogContent>
    </AlertDialogPortal>
  </AlertDialogRoot>
</template>
