import type { Item } from '@shared-pool/api-client'
import { defineStore } from 'pinia'
import { computed, ref } from 'vue'

export type ItemKindFilter = 'all' | 'web' | 'pinterest' | 'x' | 'reddit' | 'youtube' | 'image'
export type ViewMode = 'list' | 'canvas'

export const useAppStore = defineStore('app', () => {
  const activeSpaceId = ref<string>('all')
  const viewMode = ref<ViewMode>('list')
  const activeKind = ref<ItemKindFilter>('all')
  const activeTag = ref<string | null>(null)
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
      autoOrganizeOpen.value,
  )

  function selectSpace(spaceId: string) {
    activeSpaceId.value = spaceId
    activeTag.value = null
    if (spaceId === 'all' && viewMode.value === 'canvas') {
      viewMode.value = 'list'
    }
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
    activeTag.value = null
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
  }

  return {
    activeSpaceId,
    viewMode,
    activeKind,
    activeTag,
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
    selectSpace,
    setViewMode,
    openQuickAdd,
    openItem,
    closeItem,
    reset,
  }
})
