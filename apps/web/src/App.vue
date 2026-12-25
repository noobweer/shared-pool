<script setup lang="ts">
import type { Item, Space, User } from '@shared-pool/api-client'
import { keepPreviousData, useQuery, useQueryClient } from '@tanstack/vue-query'
import { useDebounce, useEventListener } from '@vueuse/core'
import { TooltipProvider } from 'reka-ui'
import { computed, onBeforeUnmount, onMounted, ref } from 'vue'
import { Toaster, toast } from 'vue-sonner'
import AiTriageModal from '@/components/AiTriageModal.vue'
import AuthView from '@/components/AuthView.vue'
import AutoOrganizeModal from '@/components/AutoOrganizeModal.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import CreateSpaceModal from '@/components/CreateSpaceModal.vue'
import EditSpaceModal from '@/components/EditSpaceModal.vue'
import ImageLightbox from '@/components/ImageLightbox.vue'
import ItemInspector from '@/components/ItemInspector.vue'
import LibraryView from '@/components/LibraryView.vue'
import QuickAddModal from '@/components/QuickAddModal.vue'
import SettingsModal from '@/components/SettingsModal.vue'
import SpaceCanvas from '@/components/SpaceCanvas.vue'
import TopChrome from '@/components/TopChrome.vue'
import { useRealtimeSync } from '@/composables/useRealtimeSync'
import { useTheme } from '@/composables/useTheme'
import { useUrlSync } from '@/composables/useUrlSync'
import { api, setUnauthorizedHandler, toApiError, uploadImageItem } from '@/lib/api'
import { normalizeFilterTag, useAppStore } from '@/stores/app'
import SolarGalleryAddLinear from '~icons/solar/gallery-add-linear'

const app = useAppStore()
const queryClient = useQueryClient()
const { resolvedTheme } = useTheme()

const booting = ref(true)
const bootError = ref(false)
const initialized = ref(true)
const currentUser = ref<User | null>(null)
const dragOverActive = ref(false)
let dragDepth = 0
let internalDrag = false

useRealtimeSync(
  computed(() => currentUser.value !== null),
  queryClient,
  { onAuthInvalid: handleLogout },
)

onMounted(() => {
  setUnauthorizedHandler(() => {
    if (currentUser.value !== null) {
      handleLogout()
    }
  })
  bootApp()
})

onBeforeUnmount(() => {
  setUnauthorizedHandler(null)
})

function consumeItemDeepLink() {
  const params = new URLSearchParams(window.location.search)
  const itemRef = params.get('item')?.trim()
  if (!itemRef) return
  app.openItem(itemRef.replace(/^pool:/i, ''))
  params.delete('item')
  const qs = params.toString()
  window.history.replaceState(
    window.history.state,
    '',
    qs ? `${window.location.pathname}?${qs}` : window.location.pathname,
  )
}

async function bootApp() {
  booting.value = true
  bootError.value = false
  try {
    const [statusRes, meRes] = await Promise.all([
      api.GET('/api/v1/auth/status'),
      api.GET('/api/v1/auth/me'),
    ])
    if (statusRes.error) {
      bootError.value = true
      return
    }
    initialized.value = statusRes.data?.initialized ?? true
    currentUser.value = meRes.data?.user ?? null
    if (currentUser.value) consumeItemDeepLink()
  } catch {
    bootError.value = true
  } finally {
    booting.value = false
  }
}

useEventListener(window, 'dragstart', () => {
  internalDrag = true
})
useEventListener(window, 'dragend', () => {
  internalDrag = false
  dragDepth = 0
  dragOverActive.value = false
})

const debouncedQuery = useDebounce(
  computed(() => app.searchQuery),
  180,
)

const spacesQuery = useQuery({
  queryKey: ['spaces'],
  enabled: computed(() => currentUser.value !== null),
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/spaces')
    if (error) throw toApiError(error, response, 'Failed to load spaces')
    return data.spaces
  },
})

const itemsQuery = useQuery({
  queryKey: computed(() => [
    'items',
    app.activeSpaceId,
    app.activeKind,
    app.activeTags.join(','),
    debouncedQuery.value,
  ]),
  enabled: computed(() => currentUser.value !== null && app.viewMode === 'list'),
  placeholderData: keepPreviousData,
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/items', {
      params: {
        query: {
          space_id: app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined,
          kind: app.activeKind !== 'all' ? app.activeKind : undefined,
          tags: app.activeTags.length > 0 ? app.activeTags : undefined,
          q: debouncedQuery.value.trim() || undefined,
          limit: 120,
        },
      },
    })
    if (error) throw toApiError(error, response, 'Failed to load items')
    return data.items
  },
})

const tagsQuery = useQuery({
  queryKey: computed(() => ['tags', app.activeSpaceId]),
  enabled: computed(() => currentUser.value !== null && app.viewMode === 'list'),
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/tags', {
      params: { query: { space_id: app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined } },
    })
    if (error) throw toApiError(error, response, 'Failed to load tags')
    return data.tags
  },
})

const aiStatusQuery = useQuery({
  queryKey: ['ai-status'],
  enabled: computed(() => currentUser.value !== null),
  staleTime: 60_000,
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/ai/status')
    if (error) throw toApiError(error, response, 'Failed to load AI status')
    return data
  },
})

const sectionsQuery = useQuery({
  queryKey: computed(() => ['sections', app.activeSpaceId]),
  enabled: computed(
    () => currentUser.value !== null && app.viewMode === 'canvas' && app.activeSpaceId !== 'all',
  ),
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/spaces/{space_id}/sections', {
      params: { path: { space_id: app.activeSpaceId } },
    })
    if (error) throw toApiError(error, response, 'Failed to load sections')
    return data.sections
  },
})

const canvasItemsQuery = useQuery({
  queryKey: computed(() => ['canvas-items', app.activeSpaceId]),
  enabled: computed(
    () => currentUser.value !== null && app.viewMode === 'canvas' && app.activeSpaceId !== 'all',
  ),
  queryFn: async () => {
    const { data, error, response } = await api.GET('/api/v1/items', {
      params: { query: { space_id: app.activeSpaceId, limit: 200 } },
    })
    if (error) throw toApiError(error, response, 'Failed to load canvas items')
    return data.items
  },
})

const spaces = computed(() => spacesQuery.data.value ?? [])
const items = computed(() => itemsQuery.data.value ?? [])
const canvasItems = computed(() => canvasItemsQuery.data.value ?? [])
const tags = computed(() => tagsQuery.data.value ?? [])
const sections = computed(() => sectionsQuery.data.value ?? [])
const activeSpace = computed(() => spaces.value.find((s) => s.id === app.activeSpaceId) ?? null)
const editingSpace = computed(() => spaces.value.find((s) => s.id === app.editingSpaceId) ?? null)
const totalItems = computed(() => spaces.value.reduce((acc, s) => acc + s.item_count, 0))
const hasActiveFilters = computed(
  () => app.activeKind !== 'all' || app.activeTags.length > 0 || app.searchQuery.trim() !== '',
)

useUrlSync(
  app,
  spaces,
  computed(() => currentUser.value !== null),
)

function clearLibraryFilters() {
  app.activeKind = 'all'
  app.activeTags = []
  app.searchQuery = ''
}

function onSelectTagFromInspector(tag: string) {
  if (app.viewMode !== 'list') {
    app.setViewMode('list')
  }
  const normalized = normalizeFilterTag(tag)
  if (normalized && !app.activeTags.includes(normalized)) {
    app.toggleTag(normalized)
  }
  app.closeItem()
}

const localSelectedItem = computed(() => {
  if (!app.selectedItemId) return null
  return (
    items.value.find((i) => i.id === app.selectedItemId || i.short_id === app.selectedItemId) ??
    canvasItems.value.find(
      (i) => i.id === app.selectedItemId || i.short_id === app.selectedItemId,
    ) ??
    null
  )
})

const fallbackItemQuery = useQuery({
  queryKey: computed(() => ['item', app.selectedItemId]),
  enabled: computed(
    () =>
      currentUser.value !== null && app.selectedItemId !== null && localSelectedItem.value === null,
  ),
  queryFn: async () => {
    if (!app.selectedItemId) return null
    const { data, error, response } = await api.GET('/api/v1/items/{id}', {
      params: { path: { id: app.selectedItemId } },
    })
    if (response.status === 404) {
      app.closeItem()
      return null
    }
    if (error) throw toApiError(error, response, 'Failed to load item')
    return data.item
  },
})

const selectedItem = computed(() => localSelectedItem.value ?? fallbackItemQuery.data.value ?? null)

function invalidateLibrary() {
  for (const key of ['items', 'canvas-items', 'item', 'spaces', 'tags', 'sections']) {
    queryClient.invalidateQueries({ queryKey: [key] })
  }
}

function handleLogout() {
  currentUser.value = null
  queryClient.clear()
  app.reset()
}

function onAuthenticated(user: User) {
  currentUser.value = user
  initialized.value = true
  consumeItemDeepLink()
}

function onSpaceCreated(space: Space) {
  invalidateLibrary()
  app.selectSpace(space.id)
}

function onSpaceDeleted(id: string) {
  if (app.activeSpaceId === id) app.selectSpace('all')
  invalidateLibrary()
}

function isEditableTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  const tag = el.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable
}

useEventListener(window, 'keydown', (e: KeyboardEvent) => {
  if (!currentUser.value) return
  if ((e.metaKey || e.ctrlKey) && (e.key.toLowerCase() === 'k' || e.code === 'KeyK')) {
    if (
      app.lightboxItem ||
      app.quickAddOpen ||
      app.settingsOpen ||
      app.createSpaceOpen ||
      app.editingSpaceId !== null ||
      app.triageOpen ||
      app.autoOrganizeOpen ||
      document.querySelector('[role="alertdialog"]')
    ) {
      return
    }
    e.preventDefault()
    app.commandOpen = !app.commandOpen
    return
  }
  if (!isEditableTarget(e.target) && !e.metaKey && !e.ctrlKey && !e.altKey) {
    if (
      !app.hasOpenOverlay &&
      (e.key === '/' || e.key.toLowerCase() === 'k' || e.code === 'KeyK')
    ) {
      e.preventDefault()
      app.commandOpen = true
      return
    }
    if ((e.key.toLowerCase() === 'n' || e.code === 'KeyN') && !app.hasOpenOverlay) {
      e.preventDefault()
      app.openQuickAdd()
    }
  }
})

useEventListener(window, 'paste', async (e: ClipboardEvent) => {
  if (!currentUser.value || isEditableTarget(e.target) || app.hasOpenOverlay) return

  const files = Array.from(e.clipboardData?.files ?? []).filter((f) => f.type.startsWith('image/'))
  if (files.length > 0 && files[0]) {
    e.preventDefault()
    const targetSpace = app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined
    const toastId = toast.loading('Uploading pasted image…')
    try {
      await uploadImageItem({ file: files[0], spaceId: targetSpace })
      invalidateLibrary()
      toast.success('Screenshot saved', { id: toastId })
    } catch {
      toast.error('Failed to upload image', { id: toastId })
    }
    return
  }

  const text = e.clipboardData?.getData('text/plain')?.trim() ?? ''
  if (/^https?:\/\/\S+$/i.test(text)) {
    e.preventDefault()
    app.openQuickAdd(text)
  }
})

function isExternalFileDrag(e: DragEvent): boolean {
  if (internalDrag) return false
  return Array.from(e.dataTransfer?.types ?? []).includes('Files')
}

function handleDragEnter(e: DragEvent) {
  if (!isExternalFileDrag(e)) return
  e.preventDefault()
  dragDepth++
  dragOverActive.value = true
}

function handleDragOver(e: DragEvent) {
  if (!isExternalFileDrag(e)) return
  e.preventDefault()
}

function handleDragLeave(e: DragEvent) {
  if (!isExternalFileDrag(e)) return
  dragDepth = Math.max(0, dragDepth - 1)
  if (dragDepth === 0) dragOverActive.value = false
}

async function handleDrop(e: DragEvent) {
  dragDepth = 0
  dragOverActive.value = false
  if (!currentUser.value || !isExternalFileDrag(e)) return
  e.preventDefault()
  const files = Array.from(e.dataTransfer?.files ?? []).filter((f) => f.type.startsWith('image/'))
  if (files.length === 0) return
  const targetSpace = app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined
  const toastId = toast.loading(`Uploading ${files.length} image(s)…`)
  let savedCount = 0
  let failedCount = 0
  for (const file of files) {
    try {
      await uploadImageItem({ file, spaceId: targetSpace })
      savedCount++
    } catch {
      failedCount++
    }
  }
  if (savedCount > 0) {
    invalidateLibrary()
  }
  if (failedCount === 0) {
    toast.success(`Saved ${savedCount} image(s)`, { id: toastId })
  } else if (savedCount > 0) {
    toast.warning(`Saved ${savedCount} of ${files.length} image(s); ${failedCount} failed`, {
      id: toastId,
    })
  } else {
    toast.error('Upload failed', { id: toastId })
  }
}
</script>

<template>
  <TooltipProvider :delay-duration="350" :skip-delay-duration="250">
    <Toaster
      position="bottom-right"
      :theme="resolvedTheme"
      :toast-options="{ style: { fontFamily: 'var(--font-sans)', fontSize: '12.5px' } }"
    />

    <div
      v-if="booting"
      role="status"
      aria-live="polite"
      class="flex min-h-dvh items-center justify-center"
    >
      <div
        aria-hidden="true"
        class="size-5 animate-spin rounded-full border-2 border-[var(--border-strong)] border-t-[var(--fg-primary)]"
      />
      <span class="sr-only">Loading Shared Pool…</span>
    </div>

    <div
      v-else-if="bootError"
      class="flex min-h-dvh flex-col items-center justify-center px-6 text-center"
    >
      <p class="text-[15px] font-semibold text-[var(--fg-primary)]">
        Cannot reach Shared Pool server
      </p>
      <p class="mt-1.5 max-w-xs text-[13px] text-[var(--fg-secondary)]">
        Check that the backend is running and try again.
      </p>
      <button
        type="button"
        class="pressable sp-active-pill mt-4 h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium"
        @click="bootApp"
      >
        Retry
      </button>
    </div>

    <AuthView
      v-else-if="!currentUser"
      :initialized="initialized"
      @authenticated="onAuthenticated"
    />

    <div
      v-else
      class="relative min-h-dvh"
      :class="app.viewMode === 'canvas' ? 'h-dvh overflow-hidden' : 'pb-16'"
      @dragenter="handleDragEnter"
      @dragover="handleDragOver"
      @dragleave="handleDragLeave"
      @drop="handleDrop"
    >
      <a
        href="#pool-main"
        class="sr-only focus:not-sr-only focus:fixed focus:top-3 focus:left-3 focus:z-[var(--z-popover)] focus:rounded-lg focus:bg-[var(--bg-active-pill)] focus:px-3 focus:py-2 focus:text-[13px] focus:text-[var(--fg-inverse)]"
      >
        Skip to library
      </a>

      <TopChrome :spaces="spaces" :total-items="totalItems" />

      <main
        v-if="app.viewMode === 'canvas' && activeSpace"
        id="pool-main"
        tabindex="-1"
        class="h-dvh w-full focus:outline-none"
      >
        <h1 class="sr-only">{{ activeSpace.name }} canvas</h1>
        <SpaceCanvas
          :space-id="activeSpace.id"
          :space-name="activeSpace.name"
          :items="canvasItems"
          :sections="sections"
          :selected-item-id="app.selectedItemId"
          @open-item="app.openItem($event)"
          @refresh="invalidateLibrary()"
          @open-auto-organize="app.autoOrganizeOpen = true"
        />
      </main>

      <LibraryView
        v-else
        :active-space="activeSpace"
        :active-space-id="app.activeSpaceId"
        :spaces="spaces"
        :items="items"
        :tags="tags"
        :tags-error="tagsQuery.isError.value"
        :selected-item-id="app.selectedItemId"
        :is-pending="itemsQuery.isPending.value"
        :is-fetching="itemsQuery.isFetching.value"
        :is-error="itemsQuery.isError.value"
        :has-active-filters="hasActiveFilters"
        @open-item="app.openItem($event)"
        @open-triage="app.triageOpen = true"
        @open-quick-add="app.openQuickAdd()"
        @clear-filters="clearLibraryFilters"
        @retry="itemsQuery.refetch()"
        @retry-tags="tagsQuery.refetch()"
      />

      <div
        v-if="dragOverActive"
        role="status"
        aria-live="polite"
        class="pointer-events-none fixed inset-3 z-[var(--z-modal)] flex items-center justify-center rounded-2xl border-2 border-dashed border-[var(--focus-ring)] bg-[var(--bg-canvas)]/85 backdrop-blur-xs"
      >
        <div class="flex flex-col items-center gap-2 text-[var(--fg-primary)]">
          <SolarGalleryAddLinear aria-hidden="true" class="size-7 text-[var(--focus-ring)]" />
          <span class="text-[14px] font-medium">Drop images to save to Shared Pool</span>
        </div>
      </div>

      <ItemInspector
        :item="selectedItem"
        :spaces="spaces"
        :ai-configured="aiStatusQuery.data.value?.configured"
        @close="app.closeItem()"
        @updated="invalidateLibrary()"
        @deleted="invalidateLibrary()"
        @zoom="app.lightboxItem = $event"
        @select-tag="onSelectTagFromInspector"
      />

      <ImageLightbox :item="app.lightboxItem" @close="app.lightboxItem = null" />

      <QuickAddModal
        v-model:open="app.quickAddOpen"
        :spaces="spaces"
        :default-space-id="app.activeSpaceId"
        :initial-url="app.quickAddInitialUrl"
        @created="invalidateLibrary()"
        @open-existing="(it: Item) => app.openItem(it.id)"
      />

      <CommandPalette
        v-model:open="app.commandOpen"
        :spaces="spaces"
        @select-item="(it: Item) => app.openItem(it.id)"
      />

      <SettingsModal
        v-model:open="app.settingsOpen"
        :user="currentUser"
        @logout="handleLogout"
        @user-updated="(u: User) => (currentUser = u)"
      />

      <CreateSpaceModal v-model:open="app.createSpaceOpen" @created="onSpaceCreated" />

      <EditSpaceModal
        :space="editingSpace"
        @close="app.editingSpaceId = null"
        @updated="invalidateLibrary()"
        @deleted="onSpaceDeleted"
      />

      <AiTriageModal
        v-model:open="app.triageOpen"
        :spaces="spaces"
        @applied="invalidateLibrary()"
      />

      <AutoOrganizeModal
        v-if="activeSpace"
        v-model:open="app.autoOrganizeOpen"
        :space-id="activeSpace.id"
        :space-name="activeSpace.name"
        :items="canvasItems"
        :sections="sections"
        @applied="invalidateLibrary()"
      />
    </div>
  </TooltipProvider>
</template>
