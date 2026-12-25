<script setup lang="ts">
import type { Item, Space } from '@shared-pool/api-client'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { onBeforeUnmount, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import SpaceSelect from '@/components/ui/SpaceSelect.vue'
import { api, toApiError, uploadImageItem } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarGalleryAddLinear from '~icons/solar/gallery-add-linear'
import SolarLinkLinear from '~icons/solar/link-linear'

const props = defineProps<{
  open: boolean
  spaces: Space[]
  defaultSpaceId: string
  initialUrl?: string
}>()

const emit = defineEmits<{
  'update:open': [val: boolean]
  created: [item: Item]
  openExisting: [item: Item]
}>()

const tab = ref<'url' | 'image'>('url')
const url = ref('')
const urlInputRef = ref<HTMLInputElement | null>(null)

function onOpenAutoFocus(e: Event) {
  e.preventDefault()
  urlInputRef.value?.focus()
}
const userNote = ref('')
const tagsInput = ref('')
const spaceId = ref('')
const selectedFile = ref<File | null>(null)
const previewSrc = ref('')
const loading = ref(false)
const duplicateItem = ref<Item | null>(null)

function revokePreview() {
  if (previewSrc.value) {
    URL.revokeObjectURL(previewSrc.value)
    previewSrc.value = ''
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (!isOpen) {
      revokePreview()
      selectedFile.value = null
      return
    }
    url.value = props.initialUrl || ''
    userNote.value = ''
    tagsInput.value = ''
    duplicateItem.value = null
    selectedFile.value = null
    revokePreview()
    tab.value = 'url'
    const inbox = props.spaces.find((s) => s.is_inbox)
    spaceId.value =
      props.defaultSpaceId !== 'all'
        ? props.defaultSpaceId
        : (inbox?.id ?? props.spaces[0]?.id ?? '')
  },
)

onBeforeUnmount(() => {
  revokePreview()
})

function pickFile(file: File | undefined) {
  if (!file) return
  if (!file.type.startsWith('image/')) {
    toast.error('Please select an image file (PNG, JPG, WebP, GIF)')
    return
  }
  selectedFile.value = file
  if (previewSrc.value) URL.revokeObjectURL(previewSrc.value)
  previewSrc.value = URL.createObjectURL(file)
  tab.value = 'image'
}

function onModalPaste(e: ClipboardEvent) {
  const files = Array.from(e.clipboardData?.files ?? []).filter((f) => f.type.startsWith('image/'))
  if (files.length > 0 && files[0]) {
    e.preventDefault()
    pickFile(files[0])
  }
}

watch(url, () => {
  duplicateItem.value = null
})

watch(tab, () => {
  duplicateItem.value = null
})

function onFileInput(e: Event) {
  const input = e.target as HTMLInputElement
  pickFile(input.files?.[0])
  input.value = ''
}

function onDrop(e: DragEvent) {
  e.preventDefault()
  pickFile(e.dataTransfer?.files?.[0])
}

function parseTags(): string[] {
  return tagsInput.value
    .split(',')
    .map((t) => t.trim().toLowerCase().replace(/^#/, ''))
    .filter(Boolean)
}

async function submit(force = false) {
  if (loading.value) return
  loading.value = true
  duplicateItem.value = null
  try {
    if (tab.value === 'image') {
      if (!selectedFile.value) {
        toast.error('Select or drop an image first')
        return
      }
      const item = await uploadImageItem({
        file: selectedFile.value,
        spaceId: spaceId.value || undefined,
        userNote: userNote.value.trim(),
        tags: parseTags(),
      })
      emit('created', item)
      emit('update:open', false)
      toast.success('Image saved')
      return
    }

    if (!url.value.trim()) return
    const { data, error, response } = await api.POST('/api/v1/items', {
      body: {
        url: url.value.trim(),
        space_id: spaceId.value || undefined,
        user_note: userNote.value.trim(),
        tags: parseTags(),
        force,
      },
    })
    if (error || !data) {
      toast.error(toApiError(error, response, 'Failed to save link').message)
      return
    }
    if (data.duplicate) {
      duplicateItem.value = data.item
      return
    }
    emit('created', data.item)
    emit('update:open', false)
    toast.success(`Saved to ${data.item.space_name || 'pool'}`)
  } catch (err) {
    toast.error(err instanceof Error ? err.message : 'Failed to save reference')
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <DialogRoot :open="open" @update:open="emit('update:open', $event)">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-modal)] bg-black/40 backdrop-blur-[1px]"
      />
      <DialogContent
        tabindex="-1"
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-modal)] max-h-[90dvh] w-[calc(100vw-24px)] max-w-[460px] -translate-x-1/2 -translate-y-1/2 overflow-y-auto overscroll-contain rounded-2xl p-5 focus:outline-none"
        @open-auto-focus="onOpenAutoFocus"
        @paste="onModalPaste"
      >
        <div class="mb-4 flex items-center justify-between">
          <div class="flex items-center gap-1 rounded-full bg-[var(--bg-subtle)] p-1">
            <button
              type="button"
              :aria-pressed="tab === 'url'"
              class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium"
              :class="tab === 'url' ? 'sp-active-pill' : 'text-[var(--fg-secondary)]'"
              @click="tab = 'url'"
            >
              <SolarLinkLinear aria-hidden="true" class="size-4" />
              <span>Link</span>
            </button>
            <button
              type="button"
              :aria-pressed="tab === 'image'"
              class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-3.5 text-[13px] font-medium"
              :class="tab === 'image' ? 'sp-active-pill' : 'text-[var(--fg-secondary)]'"
              @click="tab = 'image'"
            >
              <SolarGalleryAddLinear aria-hidden="true" class="size-4" />
              <span>Image</span>
            </button>
          </div>

          <DialogTitle class="sr-only">Add to Shared Pool</DialogTitle>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('update:open', false)">
            <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
          </IconButton>
        </div>

        <form class="space-y-3.5" @submit.prevent="submit(false)">
          <div v-if="tab === 'url'">
            <label for="quick-add-url" class="sr-only">Reference URL</label>
            <input
              id="quick-add-url"
              ref="urlInputRef"
              v-model="url"
              type="url"
              required
              autofocus
              inputmode="url"
              placeholder="Paste URL (Web, Pinterest, X, Reddit, YouTube…)"
              class="sp-field h-10 w-full rounded-xl px-3.5 text-[13.5px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div
            v-else
            class="flex flex-col items-center justify-center rounded-xl bg-[var(--bg-subtle)] p-6 text-center"
            @dragover.prevent
            @drop="onDrop"
          >
            <img
              v-if="previewSrc"
              :src="previewSrc"
              alt="Selected image preview"
              class="mb-3 max-h-44 rounded-lg object-contain"
            />
            <label
              class="pressable cursor-pointer rounded-xl bg-[var(--bg-surface)] px-4 py-2 text-[13px] font-medium shadow-[var(--shadow-card)] focus-within:outline-2 focus-within:outline-offset-2 focus-within:outline-[var(--focus-ring)]"
            >
              {{ selectedFile ? selectedFile.name : 'Choose or drop an image' }}
              <input type="file" accept="image/*" class="sr-only" @change="onFileInput" />
            </label>
          </div>

          <!-- Soft Duplicate Warning -->
          <div
            v-if="duplicateItem"
            role="status"
            class="rounded-xl bg-[var(--accent-tint)] p-3.5 text-[13px] text-[var(--fg-primary)]"
          >
            <p class="font-medium">
              Already saved in {{ duplicateItem.space_name || 'your pool' }}
              <span class="font-mono text-[12px] opacity-75">({{ duplicateItem.ref_tag }})</span>
            </p>
            <div class="mt-2.5 flex items-center gap-2">
              <button
                type="button"
                :disabled="loading"
                class="pressable sp-active-pill h-8 cursor-pointer rounded-lg px-3 text-[12.5px] font-medium disabled:opacity-50"
                @click="
                  emit('openExisting', duplicateItem);
                  emit('update:open', false)
                "
              >
                Open existing
              </button>
              <button
                type="button"
                :disabled="loading"
                class="pressable h-8 cursor-pointer rounded-lg bg-[var(--bg-surface)] px-3 text-[12.5px] font-medium shadow-[var(--shadow-card)] disabled:opacity-50"
                @click="submit(true)"
              >
                Save copy anyway
              </button>
            </div>
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div>
              <label
                for="quick-add-space"
                class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
              >
                Space
              </label>
              <SpaceSelect id="quick-add-space" v-model="spaceId" :spaces="spaces" />
            </div>
            <div>
              <label
                for="quick-add-tags"
                class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
              >
                Tags
              </label>
              <input
                id="quick-add-tags"
                v-model="tagsInput"
                type="text"
                placeholder="ui, nav, dark"
                class="sp-field h-9 w-full rounded-lg px-3 text-[13px] placeholder:text-[var(--fg-muted)]"
              />
            </div>
          </div>

          <div>
            <label for="quick-add-note" class="sr-only">Personal note</label>
            <textarea
              id="quick-add-note"
              v-model="userNote"
              rows="2"
              placeholder="Optional personal note…"
              class="sp-field w-full resize-none rounded-xl px-3.5 py-2.5 text-[13.5px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div class="flex justify-end pt-1">
            <button
              type="submit"
              :disabled="loading"
              class="pressable sp-active-pill flex h-9 cursor-pointer items-center gap-1.5 rounded-xl px-5 text-[13px] font-medium disabled:opacity-50"
            >
              {{ loading ? 'Saving…' : 'Save' }}
            </button>
          </div>
        </form>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
