<script setup lang="ts">
import type { AutoOrganizePlan, Item, Section } from '@shared-pool/api-client'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import { api } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

const props = defineProps<{
  open: boolean
  spaceId: string
  spaceName: string
  items: Item[]
  sections: Section[]
}>()

const emit = defineEmits<{
  'update:open': [v: boolean]
  applied: []
}>()

const onlyUnplaced = ref(true)
const loading = ref(false)
const loadError = ref(false)
const applying = ref(false)
const plan = ref<AutoOrganizePlan | null>(null)
const hasUnplaced = computed(() => props.items.some((i) => !i.canvas_placed))
const planModeLabel = computed(() => {
  const m = plan.value?.mode ?? ''
  if (m === 'gemini') return 'Gemini AI'
  if (m === 'embeddings') return 'Embeddings'
  if (m === 'heuristic') return 'Heuristic'
  return m
})
let planSeq = 0

async function generatePlan() {
  if (!props.spaceId || props.spaceId === 'all') return
  const seq = ++planSeq
  loading.value = true
  loadError.value = false
  plan.value = null
  try {
    const { data, error } = await api.POST('/api/v1/spaces/{space_id}/auto-organize', {
      params: { path: { space_id: props.spaceId } },
      body: { only_unplaced: onlyUnplaced.value },
    })
    if (seq !== planSeq) return
    if (error || !data) {
      loadError.value = true
      toast.error('Could not build layout plan')
      return
    }
    plan.value = data.plan
  } catch {
    if (seq !== planSeq) return
    loadError.value = true
    toast.error('Network error building layout plan')
  } finally {
    if (seq === planSeq) loading.value = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      onlyUnplaced.value = true
      if (hasUnplaced.value) {
        generatePlan()
      } else {
        planSeq++
        loading.value = false
        loadError.value = false
        plan.value = null
      }
    } else {
      planSeq++
    }
  },
)

function setOnlyUnplaced(next: boolean) {
  if (loading.value || applying.value || next === onlyUnplaced.value) return
  onlyUnplaced.value = next
  if (!props.open) return
  if (next && !hasUnplaced.value) {
    plan.value = null
    return
  }
  generatePlan()
}

function itemTitle(id: string) {
  return props.items.find((i) => i.id === id)?.title ?? id.slice(0, 8)
}

async function applyPlan() {
  if (!plan.value || applying.value || loading.value) return
  applying.value = true

  // Capture undo snapshot before applying
  const prevItems = props.items.map((it) => ({
    id: it.id,
    section_id: it.section_id ?? undefined,
    canvas_placed: it.canvas_placed,
    canvas_x: it.canvas_x,
    canvas_y: it.canvas_y,
    canvas_w: it.canvas_w || 280,
  }))
  const prevSections = props.sections.map((s) => ({
    id: s.id,
    x: s.x,
    y: s.y,
    width: s.width,
    height: s.height,
  }))

  try {
    const { data, error } = await api.POST('/api/v1/spaces/{space_id}/auto-organize/apply', {
      params: { path: { space_id: props.spaceId } },
      body: { plan: plan.value },
    })
    if (error || !data) {
      toast.error('Failed to apply layout')
      return
    }
    const createdSectionIDs = data.created_section_ids ?? []
    emit('applied')
    emit('update:open', false)

    toast.success(`Organized ${data.updated_items} item(s)`, {
      duration: 7000,
      action: {
        label: 'Undo',
        onClick: async () => {
          try {
            let deleteErrors = 0
            for (const secId of createdSectionIDs) {
              const { error: delErr } = await api.DELETE('/api/v1/sections/{id}', {
                params: { path: { id: secId } },
              })
              if (delErr) deleteErrors++
            }
            let undoErr = false
            const chunkSize = 200
            const totalChunks = Math.max(1, Math.ceil(prevItems.length / chunkSize))
            for (let i = 0; i < totalChunks; i++) {
              const { error: batchErr } = await api.POST('/api/v1/canvas/batch', {
                body: {
                  items: prevItems.slice(i * chunkSize, (i + 1) * chunkSize),
                  sections: i === 0 ? prevSections : undefined,
                },
              })
              if (batchErr) undoErr = true
            }
            if (undoErr || deleteErrors > 0) {
              emit('applied')
              toast.error('Could not fully restore previous layout')
              return
            }
            emit('applied')
            toast.success('Layout restored')
          } catch {
            toast.error('Could not restore previous layout')
          }
        },
      },
    })
  } catch {
    toast.error('Network error applying layout')
  } finally {
    applying.value = false
  }
}
</script>

<template>
  <DialogRoot :open="open" @update:open="emit('update:open', $event)">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-modal)] bg-black/40 backdrop-blur-[1px]"
      />
      <DialogContent
        tabindex="-1"
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-modal)] flex max-h-[82dvh] w-[calc(100vw-24px)] max-w-[520px] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl focus:outline-none"
        @open-auto-focus.prevent="($event.currentTarget as HTMLElement)?.focus()"
      >
        <div
          class="flex items-center justify-between border-b border-[var(--border-hair)] px-5 py-3.5"
        >
          <div class="flex items-center gap-2">
            <SolarStarsMinimalisticLinear
              aria-hidden="true"
              class="size-5 text-[var(--focus-ring)]"
            />
            <DialogTitle class="text-[15px] font-semibold">
              Auto-organize {{ spaceName }}
            </DialogTitle>
          </div>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('update:open', false)">
            <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
          </IconButton>
        </div>

        <div class="flex-1 space-y-4 overflow-y-auto overscroll-contain p-5">
          <div v-if="hasUnplaced" class="flex items-center justify-between gap-2 text-[13px]">
            <label
              class="flex items-center gap-2 text-[var(--fg-secondary)]"
              :class="loading || applying ? 'cursor-not-allowed opacity-60' : 'cursor-pointer'"
            >
              <input
                :checked="onlyUnplaced"
                :disabled="loading || applying"
                type="checkbox"
                class="size-4 accent-[var(--focus-ring)]"
                @change="setOnlyUnplaced(($event.target as HTMLInputElement).checked)"
              />
              <span>Only organize unplaced items</span>
            </label>
          </div>

          <div v-if="loading" class="space-y-2.5 py-6">
            <div class="h-14 animate-pulse rounded-xl bg-[var(--bg-subtle)]" />
            <div class="h-14 animate-pulse rounded-xl bg-[var(--bg-subtle)]" />
          </div>

          <div v-else-if="loadError" class="flex flex-col items-center py-8 text-center">
            <p class="text-[13.5px] font-medium text-[var(--fg-primary)]">
              Could not build layout plan
            </p>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)]">
              Check your connection or try again in a moment.
            </p>
            <button
              type="button"
              class="pressable mt-4 h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium hover:bg-[var(--bg-hover)]"
              @click="generatePlan"
            >
              Try again
            </button>
          </div>

          <div
            v-else-if="onlyUnplaced && !hasUnplaced && items.length > 0"
            class="flex flex-col items-center py-6 text-center"
          >
            <p class="text-[14px] font-medium text-[var(--fg-primary)]">
              Everything on this canvas is already placed
            </p>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)]">
              Add new references to organize them, or re-group the entire space from scratch.
            </p>
            <button
              type="button"
              class="pressable mt-4 h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)]"
              @click="setOnlyUnplaced(false)"
            >
              Re-organize entire canvas
            </button>
          </div>

          <div v-else-if="plan && (plan.sections?.length ?? 0) > 0" class="space-y-2.5">
            <div v-if="planModeLabel" class="flex items-center justify-end">
              <span
                class="rounded-full px-2 py-0.5 font-mono text-[10.5px] font-medium"
                :class="
                  plan.mode === 'gemini' || plan.mode === 'embeddings'
                    ? 'bg-[var(--accent-tint)] text-[var(--focus-ring)]'
                    : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)]'
                "
              >
                {{ planModeLabel }}
              </span>
            </div>
            <div
              v-for="(sec, idx) in plan.sections ?? []"
              :key="sec.existing_id || `${idx}-${sec.title}`"
              class="rounded-xl bg-[var(--bg-subtle)] p-3.5"
            >
              <div class="flex items-center justify-between gap-2">
                <span class="text-[13.5px] font-semibold text-[var(--fg-primary)]">
                  {{ sec.title }}
                </span>
                <span class="font-mono text-[11.5px] text-[var(--fg-muted)] tabular-nums">
                  {{ sec.item_ids?.length ?? 0 }} item(s)
                </span>
              </div>
              <ul class="mt-2 space-y-1 text-[12.5px] text-[var(--fg-secondary)]">
                <li v-for="id in (sec.item_ids ?? []).slice(0, 6)" :key="id" class="truncate">
                  · {{ itemTitle(id) }}
                </li>
                <li
                  v-if="(sec.item_ids?.length ?? 0) > 6"
                  class="text-[11.5px] text-[var(--fg-muted)]"
                >
                  + {{ (sec.item_ids?.length ?? 0) - 6 }} more
                </li>
              </ul>
            </div>
          </div>

          <p v-else class="py-8 text-center text-[13px] text-[var(--fg-muted)]">
            No items to organize in this space.
          </p>
        </div>

        <div
          class="flex items-center justify-end gap-2 border-t border-[var(--border-hair)] px-5 py-3"
        >
          <button
            type="button"
            :disabled="applying"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium hover:bg-[var(--bg-hover)] disabled:opacity-50"
            @click="emit('update:open', false)"
          >
            Cancel
          </button>
          <button
            type="button"
            :disabled="applying || loading || !plan || (plan.sections?.length ?? 0) === 0"
            class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
            @click="applyPlan"
          >
            {{ applying ? 'Applying…' : 'Apply layout' }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
