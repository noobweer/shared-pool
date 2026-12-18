import { useClipboard } from '@vueuse/core'
import { ref } from 'vue'
import { toast } from 'vue-sonner'

const activeCopiedRef = ref<string | null>(null)
let resetTimer: ReturnType<typeof setTimeout> | null = null

export function useCopyTag() {
  const { copy } = useClipboard({ legacy: true })

  async function copyRef(refTag: string) {
    await copy(refTag)
    activeCopiedRef.value = refTag
    if (resetTimer) clearTimeout(resetTimer)
    resetTimer = setTimeout(() => {
      if (activeCopiedRef.value === refTag) {
        activeCopiedRef.value = null
      }
    }, 1500)
    toast.success(`Copied ${refTag}`, { duration: 1800 })
  }

  return {
    activeCopiedRef,
    copyRef,
  }
}
