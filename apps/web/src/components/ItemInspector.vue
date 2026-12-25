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
import { computed, onBeforeUnmount, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import ItemInspectorActions from '@/components/inspector/ItemInspectorActions.vue'
import ItemInspectorForm from '@/components/inspector/ItemInspectorForm.vue'
import SimilarItemsSection, {
  type SimilarItemEntry,
} from '@/components/inspector/SimilarItemsSection.vue'
import { useCopyTag } from '@/composables/useCopyTag'
import { api, toApiError } from '@/lib/api'
import { normalizeFilterTag, useAppStore } from '@/stores/app'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const MAX_ITEM_TAGS = 20

const props = defineProps<{
  item: Item | null
  spaces: Space[]
  aiConfigured?: boolean
}>()

const emit = defineEmits<{
  close: []
  updated: [item: Item]
  deleted: [id: string]
  zoom: [item: Item]
  selectTag: [tag: string]
}>()

const isDesktop = useMediaQuery('(min-width: 768px)')
const app = useAppStore()
const { activeCopiedRef, copyRef } = useCopyTag()

const title = ref('')
const userNote = ref('')
const spaceId = ref('')
const tags = ref<string[]>([])
const tagDraft = ref('')
const saving = ref(false)
const deleting = ref(false)
const reEnriching = ref(false)
const imgFailed = ref(false)
const confirmDeleteOpen = ref(false)
const pendingDiscardAction = ref<'close' | { type: 'open'; item: Item } | null>(null)
const similarItems = ref<SimilarItemEntry[]>([])
let loadedItemId: string | null = null
let lastUpdatedAt = ''
let lastEnrichStatus = ''
let similarAbort: AbortController | null = null

async function loadSimilarItems(id: string) {
  similarAbort?.abort()
  const controller = new AbortController()
  similarAbort = controller
  try {
    const { data, error } = await api.GET('/api/v1/items/{id}/similar', {
      params: { path: { id }, query: { limit: 6, min_similarity: 0.35 } },
      signal: controller.signal,
    })
    if (controller.signal.aborted) return
    if (error || !data) {
      similarItems.value = []
      return
    }
    similarItems.value = data.items ?? []
  } catch {
    if (!controller.signal.aborted) {
      similarItems.value = []
    }
  }
}

function resetDraftsToItem() {
  title.value = props.item?.title ?? ''
  userNote.value = props.item?.user_note ?? ''
  spaceId.value = props.item?.space_id ?? ''
  tags.value = [...(props.item?.tags ?? [])]
  tagDraft.value = ''
}

function requestClose() {
  if (isDirty.value) {
    pendingDiscardAction.value = 'close'
    return
  }
  emit('close')
}

function selectSimilarItem(it: Item) {
  if (isDirty.value) {
    pendingDiscardAction.value = { type: 'open', item: it }
    return
  }
  app.openItem(it.id)
}

function confirmDiscardAction() {
  const action = pendingDiscardAction.value
  pendingDiscardAction.value = null
  if (!action) return
  resetDraftsToItem()
  if (action === 'close') {
    emit('close')
  } else {
    app.openItem(action.item.id)
  }
}

onBeforeUnmount(() => {
  similarAbort?.abort()
})

function preventWhenSubOverlay(e: Event) {
  if (app.lightboxItem || confirmDeleteOpen.value || pendingDiscardAction.value) {
    e.preventDefault()
    return
  }
  if (isDirty.value) {
    e.preventDefault()
    pendingDiscardAction.value = 'close'
  }
}

function parseDraftTags(raw: string): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const piece of raw.split(',')) {
    const clean = normalizeFilterTag(piece)
    if (!clean || seen.has(clean)) continue
    seen.add(clean)
    result.push(clean)
  }
  return result
}

const effectiveTags = computed(() => {
  const merged = [...tags.value]
  for (const clean of parseDraftTags(tagDraft.value)) {
    if (merged.includes(clean)) continue
    if (merged.length >= MAX_ITEM_TAGS) break
    merged.push(clean)
  }
  return merged
})

const effectiveTitle = computed(() => title.value.trim())
const isTitleInvalid = computed(() => effectiveTitle.value === '')

function tagsEqual(a: string[], b: string[]): boolean {
  if (a.length !== b.length) return false
  return a.every((v, i) => v === b[i])
}

const isDirty = computed(() => {
  if (!props.item) return false
  return (
    effectiveTitle.value !== props.item.title ||
    userNote.value !== props.item.user_note ||
    spaceId.value !== props.item.space_id ||
    !tagsEqual(effectiveTags.value, props.item.tags ?? [])
  )
})

watch(
  () => props.item,
  (it) => {
    if (!it) {
      loadedItemId = null
      lastUpdatedAt = ''
      lastEnrichStatus = ''
      imgFailed.value = false
      pendingDiscardAction.value = null
      similarAbort?.abort()
      similarItems.value = []
      return
    }
    const isNewItem = it.id !== loadedItemId
    const metadataChanged =
      !isNewItem && (it.updated_at !== lastUpdatedAt || it.enrichment_status !== lastEnrichStatus)
    lastUpdatedAt = it.updated_at
    lastEnrichStatus = it.enrichment_status
    if (!isNewItem && isDirty.value) return
    loadedItemId = it.id
    imgFailed.value = false
    title.value = it.title
    userNote.value = it.user_note
    spaceId.value = it.space_id
    tags.value = [...(it.tags ?? [])]
    tagDraft.value = ''
    if (isNewItem) {
      similarItems.value = []
      void loadSimilarItems(it.id)
    } else if (metadataChanged) {
      void loadSimilarItems(it.id)
    }
  },
  { immediate: true },
)

const isOpen = computed({
  get: () => props.item !== null,
  set: (v) => {
    if (!v) requestClose()
  },
})

function addTagFromDraft() {
  const parts = parseDraftTags(tagDraft.value)
  tagDraft.value = ''
  if (parts.length === 0) return
  let hitLimit = false
  for (const clean of parts) {
    if (tags.value.includes(clean)) continue
    if (tags.value.length >= MAX_ITEM_TAGS) {
      hitLimit = true
      break
    }
    tags.value.push(clean)
  }
  if (hitLimit) {
    toast.info(`Up to ${MAX_ITEM_TAGS} tags per reference`)
  }
}

function removeTag(tag: string) {
  tags.value = tags.value.filter((t) => t !== tag)
}

async function saveChanges() {
  if (!props.item || saving.value || deleting.value || isTitleInvalid.value) return
  if (!isDirty.value) return
  saving.value = true
  const nextTitle = effectiveTitle.value
  const nextTags = [...effectiveTags.value]
  try {
    const body: {
      title?: string
      user_note?: string
      space_id?: string
      tags?: string[]
    } = {}
    if (nextTitle !== props.item.title) body.title = nextTitle
    if (userNote.value !== props.item.user_note) body.user_note = userNote.value
    if (spaceId.value !== props.item.space_id) body.space_id = spaceId.value
    if (!tagsEqual(nextTags, props.item.tags ?? [])) body.tags = nextTags

    const { data, error, response } = await api.PATCH('/api/v1/items/{id}', {
      params: { path: { id: props.item.id } },
      body,
    })
    if (error || !data) {
      toast.error(toApiError(error, response, 'Failed to save changes').message)
      return
    }
    title.value = data.item.title
    userNote.value = data.item.user_note
    spaceId.value = data.item.space_id
    tags.value = [...(data.item.tags ?? [])]
    tagDraft.value = ''
    emit('updated', data.item)
    toast.success('Saved', { duration: 1400 })
  } catch {
    toast.error('Network error while saving')
  } finally {
    saving.value = false
  }
}

async function confirmDelete() {
  if (!props.item || deleting.value || saving.value) return
  deleting.value = true
  similarAbort?.abort()
  const id = props.item.id
  try {
    const { error, response } = await api.DELETE('/api/v1/items/{id}', {
      params: { path: { id } },
    })
    confirmDeleteOpen.value = false
    if (error) {
      toast.error(toApiError(error, response, 'Failed to delete item').message)
      return
    }
    emit('deleted', id)
    emit('close')
    toast.success('Deleted')
  } catch {
    confirmDeleteOpen.value = false
    toast.error('Network error while deleting')
  } finally {
    deleting.value = false
  }
}

async function triggerReEnrich() {
  if (!props.item || reEnriching.value || props.aiConfigured === false) return
  reEnriching.value = true
  try {
    const { error, response } = await api.POST('/api/v1/items/{id}/enrich', {
      params: { path: { id: props.item.id } },
    })
    if (error) {
      toast.error(toApiError(error, response, 'Failed to queue AI enrichment').message)
      return
    }
    toast.success('Queued for Gemini AI tagging')
  } catch {
    toast.error('Network error queueing AI enrichment')
  } finally {
    reEnriching.value = false
  }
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
        @pointer-down-outside="preventWhenSubOverlay"
        @interact-outside="preventWhenSubOverlay"
        @escape-key-down="preventWhenSubOverlay"
      >
        <DialogTitle class="sr-only">Item details</DialogTitle>

        <template v-if="item">
          <ItemInspectorActions
            :item="item"
            :copied="activeCopiedRef === item.ref_tag"
            :re-enriching="reEnriching"
            :ai-configured="aiConfigured"
            @copy-ref="copyRef(item.ref_tag)"
            @zoom="emit('zoom', $event)"
            @re-enrich="triggerReEnrich"
            @close="requestClose"
          />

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
              @select-tag="emit('selectTag', $event)"
            />
            <SimilarItemsSection :items="similarItems" @select="selectSimilarItem" />
          </div>

          <div
            class="flex items-center justify-between gap-2 border-t border-[var(--border-hair)] px-4 py-3"
          >
            <button
              type="button"
              :disabled="deleting || saving"
              class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-lg px-2.5 text-[12.5px] font-medium text-[var(--fg-muted)] hover:bg-[var(--danger-tint)] hover:text-[var(--danger)] disabled:opacity-50"
              @click="confirmDeleteOpen = true"
            >
              <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
              <span>Delete</span>
            </button>

            <button
              v-if="isDirty"
              type="button"
              :disabled="saving || deleting || isTitleInvalid"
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
  <DrawerRoot
    v-else
    v-model:open="isOpen"
    :dismissible="!app.lightboxItem && !confirmDeleteOpen && !pendingDiscardAction"
  >
    <DrawerPortal>
      <DrawerOverlay class="fixed inset-0 z-[var(--z-drawer)] bg-black/40" />
      <DrawerContent
        tabindex="-1"
        class="sp-overlay fixed inset-x-0 bottom-0 z-[var(--z-drawer)] flex max-h-[88dvh] flex-col rounded-t-2xl pb-[env(safe-area-inset-bottom)] focus:outline-none"
        @open-auto-focus.prevent="($event.currentTarget as HTMLElement)?.focus()"
        @pointer-down-outside="preventWhenSubOverlay"
        @interact-outside="preventWhenSubOverlay"
        @escape-key-down="preventWhenSubOverlay"
      >
        <DrawerTitle class="sr-only">Item details</DrawerTitle>
        <div class="mx-auto mt-3 mb-2 h-1 w-10 shrink-0 rounded-full bg-[var(--border-strong)]" />

        <template v-if="item">
          <ItemInspectorActions
            :item="item"
            :copied="activeCopiedRef === item.ref_tag"
            :re-enriching="reEnriching"
            :ai-configured="aiConfigured"
            mobile
            @copy-ref="copyRef(item.ref_tag)"
            @zoom="emit('zoom', $event)"
            @re-enrich="triggerReEnrich"
            @close="requestClose"
          />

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
              @select-tag="emit('selectTag', $event)"
            />

            <button
              v-if="isDirty"
              type="button"
              :disabled="saving || deleting || isTitleInvalid"
              class="pressable sp-active-pill h-11 w-full rounded-xl text-[14px] font-medium disabled:opacity-50"
              @click="saveChanges"
            >
              {{ saving ? 'Saving…' : 'Save changes' }}
            </button>

            <div class="border-t border-[var(--border-hair)] pt-4">
              <button
                type="button"
                :disabled="deleting || saving"
                class="pressable flex h-10 w-full items-center justify-center gap-2 rounded-xl bg-[var(--bg-subtle)] text-[13.5px] font-medium text-[var(--danger)] disabled:opacity-50"
                @click="confirmDeleteOpen = true"
              >
                <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-4" />
                <span>Delete reference</span>
              </button>
            </div>

            <SimilarItemsSection :items="similarItems" @select="selectSimilarItem" />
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
        @escape-key-down="deleting && $event.preventDefault()"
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
            @click.prevent="confirmDelete"
          >
            {{ deleting ? 'Deleting…' : 'Delete' }}
          </AlertDialogAction>
        </div>
      </AlertDialogContent>
    </AlertDialogPortal>
  </AlertDialogRoot>

  <!-- Unsaved Changes Confirmation when closing or switching references -->
  <AlertDialogRoot
    :open="pendingDiscardAction !== null"
    @update:open="(v) => !v && (pendingDiscardAction = null)"
  >
    <AlertDialogPortal>
      <AlertDialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-popover)] bg-black/45 backdrop-blur-[1px]"
      />
      <AlertDialogContent
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-popover)] w-[calc(100vw-32px)] max-w-[380px] -translate-x-1/2 -translate-y-1/2 rounded-2xl p-5"
      >
        <AlertDialogTitle class="text-[16px] font-semibold text-balance">
          Discard unsaved changes?
        </AlertDialogTitle>
        <AlertDialogDescription class="mt-1.5 text-[13.5px] text-[var(--fg-secondary)] text-pretty">
          {{
            pendingDiscardAction === 'close'
              ? 'You have unsaved edits on this reference. Closing now will discard them.'
              : 'You have unsaved edits on this reference. Switching now will discard them.'
          }}
        </AlertDialogDescription>
        <div class="mt-5 flex justify-end gap-2">
          <AlertDialogCancel
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
          >
            Keep editing
          </AlertDialogCancel>
          <AlertDialogAction
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--danger-solid)] px-4 text-[13px] font-medium text-white"
            @click.prevent="confirmDiscardAction"
          >
            {{ pendingDiscardAction === 'close' ? 'Discard & close' : 'Discard & open' }}
          </AlertDialogAction>
        </div>
      </AlertDialogContent>
    </AlertDialogPortal>
  </AlertDialogRoot>
</template>
