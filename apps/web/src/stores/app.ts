import type { Item } from '@shared-pool/api-client'
import { defineStore } from 'pinia'
import { ref } from 'vue'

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
  const triageOpen = ref(false)
  const autoOrganizeOpen = ref(false)

  function selectSpace(spaceId: string) {
    activeSpaceId.value = spaceId
    activeTag.value = null
    if (spaceId === 'all' && viewMode.value === 'canvas') {
      viewMode.value = 'list'
    }
  }

  function setViewMode(mode: ViewMode) {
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
    triageOpen,
    autoOrganizeOpen,
    selectSpace,
    setViewMode,
    openQuickAdd,
    openItem,
    closeItem,
  }
})
