import type { Item } from '@shared-pool/api-client'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'
import { toast } from 'vue-sonner'

export type ItemKindFilter = 'all' | 'web' | 'pinterest' | 'x' | 'reddit' | 'youtube' | 'image'
export type ViewMode = 'list' | 'canvas'

export const MAX_FILTER_TAGS = 10

export function normalizeFilterTag(raw: string): string {
  return raw.trim().toLowerCase().replace(/^#+/, '')
}

export function normalizeFilterTags(rawTags: string[]): string[] {
  const seen = new Set<string>()
  const result: string[] = []
  for (const raw of rawTags) {
    const normalized = normalizeFilterTag(raw)
    if (!normalized || seen.has(normalized)) continue
    seen.add(normalized)
    result.push(normalized)
    if (result.length >= MAX_FILTER_TAGS) break
  }
  return result
}

export const useAppStore = defineStore('app', () => {
  const activeSpaceId = ref<string>('all')
  const viewMode = ref<ViewMode>('list')
  const activeKind = ref<ItemKindFilter>('all')
  const activeTags = ref<string[]>([])
  const searchQuery = ref('')

  const selectedItemId = ref<string | null>(null)
  const lightboxItem = ref<Item | null>(null)

  const quickAddOpen = ref(false)
  const quickAddInitialUrl = ref('')
  const commandOpen = ref(false)
  const settingsOpen = ref(false)
  const createSpaceOpen = ref(false)
  const editingSpaceId = ref<string | null>(null)
  const triageOpen = ref(false)
  const autoOrganizeOpen = ref(false)
  const openPopoverCount = ref(0)

  const hasOpenOverlay = computed(
    () =>
      selectedItemId.value !== null ||
      lightboxItem.value !== null ||
      quickAddOpen.value ||
      commandOpen.value ||
      settingsOpen.value ||
      createSpaceOpen.value ||
      editingSpaceId.value !== null ||
      triageOpen.value ||
      autoOrganizeOpen.value ||
      openPopoverCount.value > 0,
  )

  function trackPopoverOpen(delta: 1 | -1) {
    openPopoverCount.value = Math.max(0, openPopoverCount.value + delta)
  }

  function selectSpace(spaceId: string) {
    activeSpaceId.value = spaceId
    activeTags.value = []
    if (spaceId === 'all' && viewMode.value === 'canvas') {
      viewMode.value = 'list'
    }
  }

  function toggleTag(tag: string): boolean {
    const normalized = normalizeFilterTag(tag)
    if (!normalized) return false
    if (activeTags.value.includes(normalized)) {
      activeTags.value = activeTags.value.filter((t) => t !== normalized)
      return true
    }
    if (activeTags.value.length >= MAX_FILTER_TAGS) {
      toast.info(`Up to ${MAX_FILTER_TAGS} tags can be filtered at once`)
      return false
    }
    activeTags.value = [...activeTags.value, normalized]
    return true
  }

  function removeTag(tag: string) {
    const normalized = normalizeFilterTag(tag)
    activeTags.value = activeTags.value.filter((t) => t !== normalized && t !== tag)
  }

  function setActiveTags(tags: string[]) {
    activeTags.value = normalizeFilterTags(tags)
  }

  function clearTags() {
    activeTags.value = []
  }

  function setViewMode(mode: ViewMode) {
    if (mode === 'canvas' && activeSpaceId.value === 'all') {
      viewMode.value = 'list'
      return
    }
    viewMode.value = mode
  }

  function openQuickAdd(prefillUrl = '') {
    quickAddInitialUrl.value = prefillUrl
    quickAddOpen.value = true
  }

  function openItem(id: string) {
    selectedItemId.value = id
  }

  function closeItem() {
    selectedItemId.value = null
  }

  function reset() {
    activeSpaceId.value = 'all'
    viewMode.value = 'list'
    activeKind.value = 'all'
    activeTags.value = []
    searchQuery.value = ''
    selectedItemId.value = null
    lightboxItem.value = null
    quickAddOpen.value = false
    quickAddInitialUrl.value = ''
    commandOpen.value = false
    settingsOpen.value = false
    createSpaceOpen.value = false
    editingSpaceId.value = null
    triageOpen.value = false
    autoOrganizeOpen.value = false
    openPopoverCount.value = 0
  }

  return {
    activeSpaceId,
    viewMode,
    activeKind,
    activeTags,
    searchQuery,
    selectedItemId,
    lightboxItem,
    quickAddOpen,
    quickAddInitialUrl,
    commandOpen,
    settingsOpen,
    createSpaceOpen,
    editingSpaceId,
    triageOpen,
    autoOrganizeOpen,
    hasOpenOverlay,
    trackPopoverOpen,
    selectSpace,
    toggleTag,
    removeTag,
    setActiveTags,
    clearTags,
    setViewMode,
    openQuickAdd,
    openItem,
    closeItem,
    reset,
  }
})
