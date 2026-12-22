import { useMediaQuery } from '@vueuse/core'
import { effectScope, ref } from 'vue'

const mediaScope = effectScope(true)
let canHoverRef = ref(true)
let initialized = false

function getCanHover() {
  if (!initialized && typeof window !== 'undefined') {
    initialized = true
    mediaScope.run(() => {
      canHoverRef = useMediaQuery('(hover: hover) and (pointer: fine)')
    })
  }
  return canHoverRef
}

export function useCanHover() {
  return getCanHover()
}
