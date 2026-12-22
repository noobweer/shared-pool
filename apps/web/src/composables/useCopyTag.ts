import { useClipboard } from '@vueuse/core'
import { effectScope, ref } from 'vue'
import { toast } from 'vue-sonner'

const activeCopiedRef = ref<string | null>(null)
let resetTimer: ReturnType<typeof setTimeout> | null = null
let clipboardCopy: ((text: string) => Promise<void>) | null = null
let copiedRef = ref(false)
const clipScope = effectScope(true)

function ensureClipboard() {
  if (clipboardCopy) return { copy: clipboardCopy, copied: copiedRef }
  clipScope.run(() => {
    const clip = useClipboard({ legacy: true })
    clipboardCopy = clip.copy
    copiedRef = clip.copied
  })
  return { copy: clipboardCopy!, copied: copiedRef }
}

export async function copyTextWithToast(text: string, label: string): Promise<boolean> {
  const { copy, copied } = ensureClipboard()
  try {
    await copy(text)
    if (!copied.value) {
      toast.error('Clipboard unavailable — please copy manually')
      return false
    }
    toast.success(label, { duration: 1800 })
    return true
  } catch {
    toast.error('Clipboard unavailable — please copy manually')
    return false
  }
}

export function useCopyTag() {
  async function copyRef(refTag: string) {
    const ok = await copyTextWithToast(refTag, `Copied ${refTag}`)
    if (!ok) return
    activeCopiedRef.value = refTag
    if (resetTimer) clearTimeout(resetTimer)
    resetTimer = setTimeout(() => {
      if (activeCopiedRef.value === refTag) {
        activeCopiedRef.value = null
      }
    }, 1500)
  }

  return {
    activeCopiedRef,
    copyRef,
  }
}
