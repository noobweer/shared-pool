import { ref } from 'vue'
import { toast } from 'vue-sonner'

const activeCopiedRef = ref<string | null>(null)
let resetTimer: ReturnType<typeof setTimeout> | null = null

async function writeToClipboard(text: string): Promise<boolean> {
  if (typeof navigator !== 'undefined' && navigator.clipboard?.writeText) {
    try {
      await navigator.clipboard.writeText(text)
      return true
    } catch {
      // Fall through to execCommand fallback checking its actual boolean return value.
    }
  }
  if (typeof document === 'undefined') return false
  try {
    const el = document.createElement('textarea')
    el.value = text
    el.setAttribute('readonly', '')
    el.style.position = 'fixed'
    el.style.opacity = '0'
    el.style.pointerEvents = 'none'
    document.body.appendChild(el)
    el.select()
    const ok = document.execCommand('copy')
    document.body.removeChild(el)
    return ok
  } catch {
    return false
  }
}

export async function copyTextWithToast(text: string, label: string): Promise<boolean> {
  const ok = await writeToClipboard(text)
  if (!ok) {
    toast.error('Clipboard unavailable — please copy manually')
    return false
  }
  toast.success(label, { duration: 1800 })
  return true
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
