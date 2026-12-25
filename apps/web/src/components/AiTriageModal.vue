<script setup lang="ts">
import type { Space, TriageSuggestion } from '@shared-pool/api-client'
import { DialogContent, DialogOverlay, DialogPortal, DialogRoot, DialogTitle } from 'reka-ui'
import { computed, reactive, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import SpaceSelect from '@/components/ui/SpaceSelect.vue'
import { api } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarStarsMinimalisticLinear from '~icons/solar/stars-minimalistic-linear'

const props = defineProps<{
  open: boolean
  spaces: Space[]
}>()

const emit = defineEmits<{
  'update:open': [v: boolean]
  applied: []
}>()

const loading = ref(false)
const loadError = ref(false)
const applying = ref(false)
const mode = ref('')
const suggestions = ref<TriageSuggestion[]>([])
const overrides = reactive<Record<string, string>>({})
let triageSeq = 0

const modeLabel = computed(() => {
  if (mode.value === 'gemini') return 'Gemini AI'
  if (mode.value === 'heuristic') return 'Heuristic'
  return mode.value
})

const destinationSpaces = computed(() => props.spaces.filter((s) => !s.is_inbox))

async function loadTriage() {
  const seq = ++triageSeq
  loading.value = true
  loadError.value = false
  mode.value = ''
  suggestions.value = []
  Object.keys(overrides).forEach((k) => delete overrides[k])
  try {
    const { data, error } = await api.POST('/api/v1/ai/triage-inbox')
    if (seq !== triageSeq) return
    if (error || !data) {
      loadError.value = true
      toast.error('Failed to analyze Inbox')
      return
    }
    mode.value = data.mode ?? ''
    suggestions.value = data.suggestions ?? []
    for (const s of suggestions.value) {
      overrides[s.item_id] = s.target_space_id
    }
  } catch {
    if (seq !== triageSeq) return
    loadError.value = true
    toast.error('Network error analyzing Inbox')
  } finally {
    if (seq === triageSeq) loading.value = false
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      loadTriage()
    } else {
      triageSeq++
    }
  },
)

async function applyAll() {
  if (suggestions.value.length === 0 || applying.value || loading.value) return
  applying.value = true
  const inboxSpace = props.spaces.find((s) => s.is_inbox)
  const moves = suggestions.value.map((s) => ({
    item_id: s.item_id,
    target_space_id: overrides[s.item_id] || s.target_space_id,
  }))

  try {
    const { data, error } = await api.POST('/api/v1/ai/apply-triage', {
      body: { moves },
    })
    if (error || !data) {
      toast.error('Failed to move items')
      return
    }
    emit('applied')
    emit('update:open', false)

    toast.success(`Sorted ${data.moved} item(s) out of Inbox`, {
      duration: 7000,
      action: inboxSpace
        ? {
            label: 'Undo',
            onClick: async () => {
              try {
                const { error: undoErr } = await api.POST('/api/v1/ai/apply-triage', {
                  body: {
                    moves: moves.map((m) => ({
                      item_id: m.item_id,
                      target_space_id: inboxSpace.id,
                    })),
                  },
                })
                if (undoErr) {
                  toast.error('Failed to restore items to Inbox')
                  return
                }
                emit('applied')
                toast.success('Returned items to Inbox')
              } catch {
                toast.error('Failed to restore items to Inbox')
              }
            },
          }
        : undefined,
    })
  } catch {
    toast.error('Network error moving items')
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
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-modal)] flex max-h-[82dvh] w-[calc(100vw-24px)] max-w-[560px] -translate-x-1/2 -translate-y-1/2 flex-col overflow-hidden rounded-2xl focus:outline-none"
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
            <DialogTitle class="text-[15px] font-semibold">Auto-sort Inbox</DialogTitle>
          </div>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('update:open', false)">
            <SolarCloseCircleLinear aria-hidden="true" class="size-[18px]" />
          </IconButton>
        </div>

        <div class="flex-1 space-y-3 overflow-y-auto overscroll-contain p-5">
          <div
            v-if="suggestions.length > 0"
            class="flex items-center justify-between gap-2 text-[12.5px] text-[var(--fg-secondary)]"
          >
            <span>Review proposed destinations before moving.</span>
            <span
              v-if="modeLabel"
              class="shrink-0 rounded-full px-2 py-0.5 font-mono text-[10.5px] font-medium"
              :class="
                mode === 'gemini'
                  ? 'bg-[var(--accent-tint)] text-[var(--focus-ring)]'
                  : 'bg-[var(--bg-subtle)] text-[var(--fg-secondary)]'
              "
            >
              {{ modeLabel }}
            </span>
          </div>

          <div v-if="loading" class="space-y-2.5 py-6">
            <div class="h-14 animate-pulse rounded-xl bg-[var(--bg-subtle)]" />
            <div class="h-14 animate-pulse rounded-xl bg-[var(--bg-subtle)]" />
          </div>

          <div v-else-if="loadError" class="flex flex-col items-center py-8 text-center">
            <p class="text-[13.5px] font-medium text-[var(--fg-primary)]">
              Could not analyze Inbox
            </p>
            <p class="mt-1 text-[12.5px] text-[var(--fg-secondary)]">
              Check your connection or try again in a moment.
            </p>
            <button
              type="button"
              class="pressable mt-4 h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium hover:bg-[var(--bg-hover)]"
              @click="loadTriage"
            >
              Try again
            </button>
          </div>

          <div v-else-if="suggestions.length > 0" class="space-y-2.5">
            <div
              v-for="s in suggestions"
              :key="s.item_id"
              class="flex flex-col gap-2 rounded-xl bg-[var(--bg-subtle)] p-3 sm:flex-row sm:items-center sm:justify-between"
            >
              <div class="min-w-0 flex-1">
                <div class="truncate text-[13.5px] font-medium text-[var(--fg-primary)]">
                  {{ s.item_title }}
                </div>
                <div class="text-[12px] text-[var(--fg-muted)]">{{ s.reason }}</div>
              </div>
              <div class="w-full shrink-0 sm:w-44">
                <SpaceSelect
                  :aria-label="`Destination space for ${s.item_title}`"
                  :model-value="overrides[s.item_id] || s.target_space_id"
                  :spaces="destinationSpaces"
                  @update:model-value="overrides[s.item_id] = $event"
                />
              </div>
            </div>
          </div>

          <p v-else class="py-8 text-center text-[13px] text-[var(--fg-muted)]">
            Inbox is already empty!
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
            :disabled="applying || loading || suggestions.length === 0"
            class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
            @click="applyAll"
          >
            {{ applying ? 'Moving…' : `Move ${suggestions.length} item(s)` }}
          </button>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>
</template>
