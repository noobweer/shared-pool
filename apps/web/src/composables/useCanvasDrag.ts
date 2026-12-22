import type { Item, Section } from '@shared-pool/api-client'
import { type Ref, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import {
  CARD_CENTER_OFFSET_Y,
  DEFAULT_CARD_W,
  findContainingSection,
  type ItemRect,
  MIN_SECTION_H,
  MIN_SECTION_W,
  type SectionRect,
} from '@/components/canvas/canvasMath'
import { safeReleasePointerCapture, safeSetPointerCapture } from '@/composables/usePinchZoom'
import { api } from '@/lib/api'

interface UseCanvasDragOptions {
  spaceId: Ref<string>
  items: Ref<Item[]>
  sections: Ref<Section[]>
  placedItems: Ref<Item[]>
  zoom: Ref<number>
  spaceHeld: Ref<boolean>
  touchCount: () => number
  onOpenItem: (id: string) => void
  onRefresh: () => void
}

export function useCanvasDrag(opts: UseCanvasDragOptions) {
  const itemPosOverrides = reactive<Record<string, ItemRect>>({})
  const sectionPosOverrides = reactive<Record<string, SectionRect>>({})
  const draggingItemId = ref<string | null>(null)
  const inFlightSaves = ref(0)
  let activeDragCleanup: (() => void) | null = null

  function clearOverrides() {
    Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
  }

  function cancelActiveDrag() {
    if (activeDragCleanup) {
      activeDragCleanup()
      activeDragCleanup = null
    }
    const cancelledId = draggingItemId.value
    draggingItemId.value = null
    if (inFlightSaves.value === 0) {
      clearOverrides()
    } else if (cancelledId) {
      delete itemPosOverrides[cancelledId]
    }
  }

  function getItemRect(it: Item): ItemRect {
    return (
      itemPosOverrides[it.id] ?? {
        x: it.canvas_x,
        y: it.canvas_y,
        w: it.canvas_w || DEFAULT_CARD_W,
        sectionId: it.section_id ?? null,
      }
    )
  }

  function getSectionRect(sec: Section): SectionRect {
    return (
      sectionPosOverrides[sec.id] ?? {
        x: sec.x,
        y: sec.y,
        width: sec.width,
        height: sec.height,
      }
    )
  }

  watch(opts.spaceId, () => {
    cancelActiveDrag()
    clearOverrides()
  })

  watch(opts.items, () => {
    if (!activeDragCleanup && inFlightSaves.value === 0) {
      Object.keys(itemPosOverrides).forEach((k) => delete itemPosOverrides[k])
    }
  })

  watch(opts.sections, () => {
    if (!activeDragCleanup && inFlightSaves.value === 0) {
      Object.keys(sectionPosOverrides).forEach((k) => delete sectionPosOverrides[k])
    }
  })

  function onCardPointerDown(e: PointerEvent, it: Item) {
    if (e.button !== 0 || opts.spaceHeld.value || activeDragCleanup) return
    if ((e.target as HTMLElement).closest('button, a')) return

    const pointerId = e.pointerId
    const startX = e.clientX
    const startY = e.clientY
    const orig = getItemRect(it)
    let moved = false
    const targetEl = e.currentTarget as HTMLElement
    safeSetPointerCapture(targetEl, pointerId)

    const cleanup = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      if (activeDragCleanup === cleanup) activeDragCleanup = null
      if (draggingItemId.value === it.id) draggingItemId.value = null
      safeReleasePointerCapture(targetEl, pointerId)
    }

    const deadzone = e.pointerType === 'touch' ? 8 : 5
    const onMove = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId || opts.touchCount() >= 2) return
      const dx = ev.clientX - startX
      const dy = ev.clientY - startY
      if (!moved && Math.hypot(dx, dy) < deadzone) return
      moved = true
      draggingItemId.value = it.id
      itemPosOverrides[it.id] = {
        x: Math.round(orig.x + dx / opts.zoom.value),
        y: Math.round(orig.y + dy / opts.zoom.value),
        w: orig.w,
        sectionId: orig.sectionId,
      }
    }

    const onCancel = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      delete itemPosOverrides[it.id]
    }

    const onUp = async (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      if (!moved) {
        opts.onOpenItem(it.id)
        return
      }

      const finalRect = itemPosOverrides[it.id]
      if (!finalRect) return
      const sec = findContainingSection(
        opts.sections.value,
        getSectionRect,
        finalRect.x + finalRect.w / 2,
        finalRect.y + CARD_CENTER_OFFSET_Y,
      )
      finalRect.sectionId = sec?.id ?? null

      inFlightSaves.value++
      try {
        const { error } = await api.POST('/api/v1/canvas/batch', {
          body: {
            items: [
              {
                id: it.id,
                section_id: finalRect.sectionId ?? undefined,
                canvas_placed: true,
                canvas_x: finalRect.x,
                canvas_y: finalRect.y,
                canvas_w: finalRect.w,
              },
            ],
          },
        })
        if (error) {
          delete itemPosOverrides[it.id]
          toast.error('Failed to save card position')
          return
        }
        opts.onRefresh()
      } catch {
        delete itemPosOverrides[it.id]
        toast.error('Failed to save card position')
      } finally {
        inFlightSaves.value--
      }
    }

    activeDragCleanup = cleanup
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
  }

  function onSectionDragStart(e: PointerEvent, sec: Section) {
    if (e.button !== 0 || opts.spaceHeld.value || activeDragCleanup) return
    if ((e.target as HTMLElement).closest('button, input')) return

    const pointerId = e.pointerId
    const startX = e.clientX
    const startY = e.clientY
    const origSec = getSectionRect(sec)
    const childItems = opts.placedItems.value.filter((it) => {
      const r = getItemRect(it)
      if (r.sectionId === sec.id) return true
      const cx = r.x + r.w / 2
      const cy = r.y + CARD_CENTER_OFFSET_Y
      return (
        cx >= origSec.x &&
        cx <= origSec.x + origSec.width &&
        cy >= origSec.y &&
        cy <= origSec.y + origSec.height
      )
    })
    const origChildren = childItems.map((it) => ({ id: it.id, rect: { ...getItemRect(it) } }))

    let moved = false
    const originSpaceId = opts.spaceId.value
    const targetEl = e.currentTarget as HTMLElement
    safeSetPointerCapture(targetEl, pointerId)
    const cleanup = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      if (activeDragCleanup === cleanup) activeDragCleanup = null
      safeReleasePointerCapture(targetEl, pointerId)
    }
    const rollback = () => {
      delete sectionPosOverrides[sec.id]
      for (const c of origChildren) delete itemPosOverrides[c.id]
    }

    const onMove = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId || opts.touchCount() >= 2) return
      const dx = (ev.clientX - startX) / opts.zoom.value
      const dy = (ev.clientY - startY) / opts.zoom.value
      if (!moved && Math.hypot(ev.clientX - startX, ev.clientY - startY) < 4) return
      moved = true
      sectionPosOverrides[sec.id] = {
        x: Math.round(origSec.x + dx),
        y: Math.round(origSec.y + dy),
        width: origSec.width,
        height: origSec.height,
      }
      for (const c of origChildren) {
        itemPosOverrides[c.id] = {
          x: Math.round(c.rect.x + dx),
          y: Math.round(c.rect.y + dy),
          w: c.rect.w,
          sectionId: sec.id,
        }
      }
    }

    const onCancel = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      rollback()
    }

    const onUp = async (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      if (!moved) return
      const finalSec = sectionPosOverrides[sec.id]
      if (!finalSec) return

      inFlightSaves.value++
      try {
        const { error } = await api.POST('/api/v1/canvas/batch', {
          body: {
            sections: [{ id: sec.id, ...finalSec }],
            items: origChildren.map((c) => {
              const r = itemPosOverrides[c.id] ?? c.rect
              return {
                id: c.id,
                section_id: sec.id,
                canvas_placed: true,
                canvas_x: r.x,
                canvas_y: r.y,
                canvas_w: r.w,
              }
            }),
          },
        })
        if (opts.spaceId.value !== originSpaceId) return
        if (error) {
          rollback()
          toast.error('Failed to save section position')
          return
        }
        opts.onRefresh()
      } catch {
        if (opts.spaceId.value === originSpaceId) {
          rollback()
          toast.error('Failed to save section position')
        }
      } finally {
        inFlightSaves.value--
      }
    }

    activeDragCleanup = cleanup
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
  }

  function onSectionResizeStart(e: PointerEvent, sec: Section) {
    if (e.button !== 0 || activeDragCleanup) return
    e.stopPropagation()
    const pointerId = e.pointerId
    const startX = e.clientX
    const startY = e.clientY
    const orig = getSectionRect(sec)
    const targetEl = e.currentTarget as HTMLElement
    safeSetPointerCapture(targetEl, pointerId)

    const cleanup = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onCancel)
      if (activeDragCleanup === cleanup) activeDragCleanup = null
      safeReleasePointerCapture(targetEl, pointerId)
    }

    const onMove = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      sectionPosOverrides[sec.id] = {
        x: orig.x,
        y: orig.y,
        width: Math.max(
          MIN_SECTION_W,
          Math.round(orig.width + (ev.clientX - startX) / opts.zoom.value),
        ),
        height: Math.max(
          MIN_SECTION_H,
          Math.round(orig.height + (ev.clientY - startY) / opts.zoom.value),
        ),
      }
    }

    const onCancel = (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      delete sectionPosOverrides[sec.id]
    }

    const onUp = async (ev: PointerEvent) => {
      if (ev.pointerId !== pointerId) return
      cleanup()
      const finalSec = sectionPosOverrides[sec.id]
      if (!finalSec) return
      inFlightSaves.value++
      try {
        const { error } = await api.PATCH('/api/v1/sections/{id}', {
          params: { path: { id: sec.id } },
          body: { width: finalSec.width, height: finalSec.height },
        })
        if (error) {
          delete sectionPosOverrides[sec.id]
          toast.error('Failed to resize section')
          return
        }
        opts.onRefresh()
      } catch {
        delete sectionPosOverrides[sec.id]
        toast.error('Failed to resize section')
      } finally {
        inFlightSaves.value--
      }
    }

    activeDragCleanup = cleanup
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onCancel)
  }

  onBeforeUnmount(() => {
    cancelActiveDrag()
  })

  return {
    draggingItemId,
    getItemRect,
    getSectionRect,
    cancelActiveDrag,
    onCardPointerDown,
    onSectionDragStart,
    onSectionResizeStart,
  }
}
