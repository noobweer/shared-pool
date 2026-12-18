<script setup lang="ts">
import type { Item, Space, User } from '@shared-pool/api-client'
import { useQuery, useQueryClient } from '@tanstack/vue-query'
import { useDebounce, useEventListener } from '@vueuse/core'
import { TooltipProvider } from 'reka-ui'
import { computed, onMounted, ref } from 'vue'
import { Toaster, toast } from 'vue-sonner'
import AiTriageModal from '@/components/AiTriageModal.vue'
import AuthView from '@/components/AuthView.vue'
import AutoOrganizeModal from '@/components/AutoOrganizeModal.vue'
import CommandPalette from '@/components/CommandPalette.vue'
import CreateSpaceModal from '@/components/CreateSpaceModal.vue'
import EditSpaceModal from '@/components/EditSpaceModal.vue'
import FilterBar from '@/components/FilterBar.vue'
import ImageLightbox from '@/components/ImageLightbox.vue'
import ItemCard from '@/components/ItemCard.vue'
import ItemInspector from '@/components/ItemInspector.vue'
import QuickAddModal from '@/components/QuickAddModal.vue'
import SettingsModal from '@/components/SettingsModal.vue'
import SpaceCanvas from '@/components/SpaceCanvas.vue'
import TopChrome from '@/components/TopChrome.vue'
import { useTheme } from '@/composables/useTheme'
import { api, uploadImageItem } from '@/lib/api'
import { useAppStore } from '@/stores/app'
import SolarAddCircleLinear from '~icons/solar/add-circle-linear'
import SolarGalleryAddLinear from '~icons/solar/gallery-add-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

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

onMounted(() => {
  bootApp()
})

const debouncedQuery = useDebounce(
  computed(() => app.searchQuery),
  180,
)

const spacesQuery = useQuery({
  queryKey: ['spaces'],
  enabled: computed(() => currentUser.value !== null),
  queryFn: async () => {
    const { data, error } = await api.GET('/api/v1/spaces')
    if (error) throw error
    return data.spaces
  },
})

const itemsQuery = useQuery({
  queryKey: computed(() => [
    'items',
    app.activeSpaceId,
    app.activeKind,
    app.activeTag,
    debouncedQuery.value,
  ]),
  enabled: computed(() => currentUser.value !== null),
  queryFn: async () => {
    const { data, error } = await api.GET('/api/v1/items', {
      params: {
        query: {
          space_id: app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined,
          kind: app.activeKind !== 'all' ? app.activeKind : undefined,
          tag: app.activeTag ?? undefined,
          q: debouncedQuery.value.trim() || undefined,
          limit: 120,
        },
      },
    })
    if (error) throw error
    return data.items
  },
})

const tagsQuery = useQuery({
  queryKey: computed(() => ['tags', app.activeSpaceId]),
  enabled: computed(() => currentUser.value !== null),
  queryFn: async () => {
    const { data, error } = await api.GET('/api/v1/tags', {
      params: {
        query: {
          space_id: app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined,
        },
      },
    })
    if (error) throw error
    return data.tags
  },
})

const sectionsQuery = useQuery({
  queryKey: computed(() => ['sections', app.activeSpaceId]),
  enabled: computed(() => currentUser.value !== null && app.activeSpaceId !== 'all'),
  queryFn: async () => {
    const { data, error } = await api.GET('/api/v1/spaces/{space_id}/sections', {
      params: { path: { space_id: app.activeSpaceId } },
    })
    if (error) throw error
    return data.sections
  },
})

const canvasItemsQuery = useQuery({
  queryKey: computed(() => ['canvas-items', app.activeSpaceId]),
  enabled: computed(() => currentUser.value !== null && app.activeSpaceId !== 'all'),
  queryFn: async () => {
    const { data, error } = await api.GET('/api/v1/items', {
      params: {
        query: {
          space_id: app.activeSpaceId,
          limit: 200,
        },
      },
    })
    if (error) throw error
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
  () => app.activeKind !== 'all' || app.activeTag !== null || app.searchQuery.trim() !== '',
)

function clearLibraryFilters() {
  app.activeKind = 'all'
  app.activeTag = null
  app.searchQuery = ''
}

const localSelectedItem = computed(() => {
  if (!app.selectedItemId) return null
  return (
    items.value.find((i) => i.id === app.selectedItemId) ??
    canvasItems.value.find((i) => i.id === app.selectedItemId) ??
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
    const { data, error } = await api.GET('/api/v1/items/{id}', {
      params: { path: { id: app.selectedItemId } },
    })
    if (error) throw error
    return data.item
  },
})

const selectedItem = computed(() => localSelectedItem.value ?? fallbackItemQuery.data.value ?? null)

function invalidateLibrary() {
  queryClient.invalidateQueries({ queryKey: ['items'] })
  queryClient.invalidateQueries({ queryKey: ['canvas-items'] })
  queryClient.invalidateQueries({ queryKey: ['item'] })
  queryClient.invalidateQueries({ queryKey: ['spaces'] })
  queryClient.invalidateQueries({ queryKey: ['tags'] })
  queryClient.invalidateQueries({ queryKey: ['sections'] })
}

function handleLogout() {
  currentUser.value = null
  queryClient.clear()
  app.reset()
}

function onAuthenticated(user: User) {
  currentUser.value = user
  initialized.value = true
  invalidateLibrary()
}

function onSpaceCreated(space: Space) {
  invalidateLibrary()
  app.selectSpace(space.id)
}

function onSpaceDeleted(id: string) {
  if (app.activeSpaceId === id) {
    app.selectSpace('all')
  }
  invalidateLibrary()
}

function isEditableTarget(el: EventTarget | null): boolean {
  if (!(el instanceof HTMLElement)) return false
  const tag = el.tagName
  return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || el.isContentEditable
}

// Global keyboard shortcuts (Cmd/Ctrl+K, N)
useEventListener(window, 'keydown', (e: KeyboardEvent) => {
  if (!currentUser.value) return
  if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
    e.preventDefault()
    app.commandOpen = !app.commandOpen
    return
  }
  if (!isEditableTarget(e.target) && !e.metaKey && !e.ctrlKey && !e.altKey) {
    if (e.key.toLowerCase() === 'n' && !app.hasOpenOverlay) {
      e.preventDefault()
      app.openQuickAdd()
    }
  }
})

// Global Ctrl+V quick capture (URL or screenshot) without ever blocking input paste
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
  const types = Array.from(e.dataTransfer?.types ?? [])
  return types.includes('Files')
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
  if (dragDepth === 0) {
    dragOverActive.value = false
  }
}

// Global drag & drop image upload (strictly external OS files only)
async function handleDrop(e: DragEvent) {
  dragDepth = 0
  dragOverActive.value = false
  if (!currentUser.value || !isExternalFileDrag(e)) return
  e.preventDefault()
  const files = Array.from(e.dataTransfer?.files ?? []).filter((f) => f.type.startsWith('image/'))
  if (files.length === 0) return
  const targetSpace = app.activeSpaceId !== 'all' ? app.activeSpaceId : undefined
  const toastId = toast.loading(`Uploading ${files.length} image(s)…`)
  try {
    for (const file of files) {
      await uploadImageItem({ file, spaceId: targetSpace })
    }
    invalidateLibrary()
    toast.success(`Saved ${files.length} image(s)`, { id: toastId })
  } catch {
    toast.error('Upload failed', { id: toastId })
  }
}
</script>

<template>
  <TooltipProvider :delay-duration="350" :skip-delay-duration="250">
    <Toaster
      position="bottom-right"
      :theme="resolvedTheme"
      :toast-options="{
        style: {
          fontFamily: 'var(--font-sans)',
          fontSize: '12.5px',
        },
      }"
    />

    <!-- Booting skeleton -->
    <div v-if="booting" class="flex min-h-dvh items-center justify-center">
      <div
        class="size-5 animate-spin rounded-full border-2 border-[var(--border-strong)] border-t-[var(--fg-primary)]"
      />
    </div>

    <!-- Server unreachable during boot -->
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

    <!-- Setup / Login -->
    <AuthView
      v-else-if="!currentUser"
      :initialized="initialized"
      @authenticated="onAuthenticated"
    />

    <!-- Main Pool Workspace -->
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

      <!-- Infinite Canvas Mode -->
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

      <!-- Library / Masonry Mode -->
      <template v-else>
        <FilterBar :tags="tags" />

        <!-- Inbox AI Triage Bar (shown only when Inbox has items) -->
        <div
          v-if="activeSpace?.is_inbox && items.length > 0"
          class="flex w-full items-center justify-between gap-3 px-4 pb-4 sm:px-6"
        >
          <div class="flex items-center gap-2 text-[13px] text-[var(--fg-secondary)]">
            <span class="font-mono text-[12px] text-[var(--fg-primary)] tabular-nums">{{
              items.length
            }}</span>
            <span>unsorted item(s) in Inbox</span>
          </div>
          <button
            type="button"
            class="pressable flex h-8 cursor-pointer items-center gap-1.5 rounded-full bg-[var(--accent-tint)] px-3.5 text-[12.5px] font-medium text-[var(--focus-ring)]"
            @click="app.triageOpen = true"
          >
            <SolarStarsMinimalisticLinear aria-hidden="true" class="size-4" />
            <span>Auto-sort Inbox</span>
          </button>
        </div>

        <main id="pool-main" tabindex="-1" class="w-full px-4 focus:outline-none sm:px-6">
          <h1 class="sr-only">
            {{
              app.activeSpaceId === 'all'
                ? 'All Pool references'
                : (spaces.find((s) => s.id === app.activeSpaceId)?.name ?? 'Space references')
            }}
          </h1>

          <!-- Loading skeletons -->
          <div
            v-if="itemsQuery.isPending.value"
            class="columns-1 gap-4 sm:columns-2 md:columns-3 lg:columns-4 xl:columns-5 2xl:columns-6"
          >
            <div
              v-for="n in 8"
              :key="n"
              class="sp-card-surface mb-4 break-inside-avoid overflow-hidden rounded-2xl"
            >
              <div
                class="animate-pulse bg-[var(--bg-subtle)]"
                :style="{ height: `${160 + (n % 3) * 60}px` }"
              />
              <div class="space-y-2 p-3.5">
                <div class="h-4 w-3/4 animate-pulse rounded bg-[var(--bg-subtle)]" />
                <div class="h-3 w-1/2 animate-pulse rounded bg-[var(--bg-subtle)]" />
              </div>
            </div>
          </div>

          <!-- Error State -->
          <div
            v-else-if="itemsQuery.isError.value"
            class="mx-auto mt-20 flex max-w-xs flex-col items-center text-center"
          >
            <h2 class="text-[14px] font-semibold text-balance">Failed to load references</h2>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
              Could not fetch items from the server. Check your connection and retry.
            </p>
            <button
              type="button"
              class="pressable sp-active-pill mt-4 h-9 cursor-pointer rounded-full px-4 text-[12.5px] font-medium"
              @click="itemsQuery.refetch()"
            >
              Retry
            </button>
          </div>

          <!-- Masonry Grid -->
          <div
            v-else-if="items.length > 0"
            class="columns-1 gap-4 sm:columns-2 md:columns-3 lg:columns-4 xl:columns-5 2xl:columns-6"
          >
            <ItemCard
              v-for="item in items"
              :key="item.id"
              :item="item"
              :selected="app.selectedItemId === item.id"
              :show-space="app.activeSpaceId === 'all'"
              @open="app.openItem($event.id)"
            />
          </div>

          <!-- Filtered Zero State -->
          <div
            v-else-if="hasActiveFilters"
            class="mx-auto mt-20 flex max-w-xs flex-col items-center text-center"
          >
            <h2 class="text-[14px] font-semibold text-balance">No matching references</h2>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
              Try adjusting your search query, source category, or tag filter.
            </p>
            <button
              type="button"
              class="pressable mt-4 h-9 cursor-pointer rounded-full bg-[var(--bg-subtle)] px-4 text-[12.5px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
              @click="clearLibraryFilters"
            >
              Clear filters
            </button>
          </div>

          <!-- Empty State (one clear next action per baseline-ui) -->
          <div v-else class="mx-auto mt-20 flex max-w-xs flex-col items-center text-center">
            <div
              class="mb-3 flex size-11 items-center justify-center rounded-2xl bg-[var(--bg-subtle)] text-[var(--fg-muted)]"
            >
              <SolarGalleryAddLinear class="size-5" />
            </div>
            <h2 class="text-[14px] font-semibold text-balance">Nothing in this view yet</h2>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)] text-pretty">
              Paste any link or screenshot anywhere with <kbd class="sp-kbd">Ctrl+V</kbd>, drag an
              image in, or add your first reference.
            </p>
            <button
              type="button"
              class="pressable sp-active-pill mt-4 flex h-8 cursor-pointer items-center gap-1.5 rounded-full px-4 text-[12.5px] font-medium"
              @click="app.openQuickAdd()"
            >
              <SolarAddCircleLinear class="size-4" />
              <span>Add reference</span>
            </button>
          </div>
        </main>
      </template>

      <!-- Drag-and-drop overlay -->
      <div
        v-if="dragOverActive"
        class="pointer-events-none fixed inset-3 z-[var(--z-modal)] flex items-center justify-center rounded-2xl border-2 border-dashed border-[var(--focus-ring)] bg-[var(--bg-canvas)]/85 backdrop-blur-xs"
      >
        <div class="flex flex-col items-center gap-2 text-[var(--fg-primary)]">
          <SolarGalleryAddLinear class="size-7 text-[var(--focus-ring)]" />
          <span class="text-[14px] font-medium">Drop images to save to Shared Pool</span>
        </div>
      </div>

      <!-- Overlays & Drawers -->
      <ItemInspector
        :item="selectedItem"
        :spaces="spaces"
        @close="app.closeItem()"
        @updated="invalidateLibrary()"
        @deleted="invalidateLibrary()"
        @zoom="app.lightboxItem = $event"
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
