<script setup lang="ts">
import type { APIToken, Invite, User } from '@shared-pool/api-client'
import {
  AlertDialogAction,
  AlertDialogCancel,
  AlertDialogContent,
  AlertDialogDescription,
  AlertDialogOverlay,
  AlertDialogPortal,
  AlertDialogRoot,
  AlertDialogTitle,
  DialogContent,
  DialogOverlay,
  DialogPortal,
  DialogRoot,
  DialogTitle,
} from 'reka-ui'
import { computed, nextTick, ref, watch } from 'vue'
import { toast } from 'vue-sonner'
import IconButton from '@/components/ui/IconButton.vue'
import { useCanHover } from '@/composables/useCanHover'
import { copyTextWithToast } from '@/composables/useCopyTag'
import { useTheme, type ThemePreference } from '@/composables/useTheme'
import { API_BASE_URL, api } from '@/lib/api'
import SolarCloseCircleLinear from '~icons/solar/close-circle-linear'
import SolarCopyLinear from '~icons/solar/copy-linear'
import SolarKeyLinear from '~icons/solar/key-linear'
import SolarLogout2Linear from '~icons/solar/logout-2-linear'
import SolarPenLinear from '~icons/solar/pen-linear'
import SolarTrashBinMinimalisticLinear from '~icons/solar/trash-bin-minimalistic-linear'

const props = defineProps<{
  open: boolean
  user: User
}>()

const emit = defineEmits<{
  'update:open': [v: boolean]
  logout: []
  userUpdated: [user: User]
}>()

const { preference, setTheme } = useTheme()
const canHover = useCanHover()

function onCloseAutoFocus(e: Event) {
  if (!canHover.value) e.preventDefault()
}

const tokens = ref<APIToken[]>([])
const invites = ref<Invite[]>([])
const aiStatus = ref<{ configured: boolean; model: string; pending_count: number } | null>(null)
const newTokenName = ref('')
const revealedToken = ref('')
const loading = ref(false)
const creatingInvite = ref(false)
const unlinkingTelegram = ref(false)
const tokenToRevoke = ref<APIToken | null>(null)
const revoking = ref(false)
const editingName = ref(false)
const nameDraft = ref('')
const nameInputRef = ref<HTMLInputElement | null>(null)
const savingName = ref(false)
const deletingInviteCode = ref<string | null>(null)
let loadSeq = 0

async function loadData() {
  const seq = ++loadSeq
  try {
    const [tokRes, invRes, aiRes] = await Promise.all([
      api.GET('/api/v1/auth/tokens'),
      props.user.role === 'owner'
        ? api.GET('/api/v1/auth/invites')
        : Promise.resolve({ data: null, error: null }),
      api.GET('/api/v1/ai/status'),
    ])
    if (seq !== loadSeq) return
    if (tokRes.error || invRes.error || aiRes.error) {
      toast.error('Some settings could not be loaded')
    }
    if (tokRes.data) tokens.value = tokRes.data.tokens ?? []
    if (invRes.data) invites.value = invRes.data.invites ?? []
    if (aiRes.data) aiStatus.value = aiRes.data
  } catch {
    if (seq !== loadSeq) return
    toast.error('Network error loading settings')
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      revealedToken.value = ''
      editingName.value = false
      loadData()
    } else {
      loadSeq++
      revealedToken.value = ''
      editingName.value = false
      tokenToRevoke.value = null
    }
  },
)

function startEditName() {
  nameDraft.value = props.user.display_name
  editingName.value = true
  nextTick(() => {
    nameInputRef.value?.focus()
    nameInputRef.value?.select()
  })
}

async function saveDisplayName() {
  if (savingName.value) return
  const next = nameDraft.value.trim()
  if (!next || next === props.user.display_name) {
    editingName.value = false
    return
  }
  savingName.value = true
  try {
    const { data, error } = await api.PATCH('/api/v1/auth/me', {
      body: { display_name: next },
    })
    if (error || !data) {
      toast.error('Failed to update name')
      return
    }
    emit('userUpdated', data.user)
    editingName.value = false
    toast.success('Name updated')
  } catch {
    toast.error('Network error updating name')
  } finally {
    savingName.value = false
  }
}

async function createToken() {
  if (loading.value || !newTokenName.value.trim()) return
  loading.value = true
  try {
    const { data, error } = await api.POST('/api/v1/auth/tokens', {
      body: { name: newTokenName.value.trim() },
    })
    if (error || !data) {
      toast.error((error as { detail?: string } | null)?.detail || 'Failed to create token')
      return
    }
    if (!props.open) {
      tokens.value.unshift(data.token)
      return
    }
    revealedToken.value = data.raw_token
    newTokenName.value = ''
    tokens.value.unshift(data.token)
    await copyTextWithToast(data.raw_token, 'API token created & copied')
  } catch {
    toast.error('Network error creating token')
  } finally {
    loading.value = false
  }
}

async function confirmRevokeToken() {
  if (!tokenToRevoke.value || revoking.value) return
  revoking.value = true
  const target = tokenToRevoke.value
  try {
    const { error } = await api.DELETE('/api/v1/auth/tokens/{id}', {
      params: { path: { id: target.id } },
    })
    if (error) {
      toast.error('Failed to revoke token')
      return
    }
    tokens.value = tokens.value.filter((t) => t.id !== target.id)
    tokenToRevoke.value = null
    toast.success(`Revoked "${target.name}"`)
  } catch {
    toast.error('Network error revoking token')
  } finally {
    revoking.value = false
  }
}

async function unlinkTelegram() {
  if (unlinkingTelegram.value) return
  unlinkingTelegram.value = true
  try {
    const { error } = await api.DELETE('/api/v1/auth/telegram')
    if (error) {
      toast.error('Failed to unlink Telegram')
      return
    }
    emit('userUpdated', { ...props.user, telegram_linked: false })
    toast.success('Telegram account unlinked')
  } catch {
    toast.error('Network error unlinking Telegram')
  } finally {
    unlinkingTelegram.value = false
  }
}

function inviteLink(code: string): string {
  return `${window.location.origin}/?invite=${encodeURIComponent(code)}`
}

function inviteStatus(inv: Invite): 'Used' | 'Expired' | 'Active' {
  if (inv.used_at) return 'Used'
  if (new Date(inv.expires_at).getTime() <= Date.now()) return 'Expired'
  return 'Active'
}

async function createInvite() {
  if (creatingInvite.value) return
  creatingInvite.value = true
  try {
    const { data, error } = await api.POST('/api/v1/auth/invites')
    if (error || !data) {
      toast.error((error as { detail?: string } | null)?.detail || 'Failed to create invite')
      return
    }
    invites.value.unshift(data.invite)
    await copyTextWithToast(inviteLink(data.invite.code), 'Invite link copied')
  } catch {
    toast.error('Network error creating invite')
  } finally {
    creatingInvite.value = false
  }
}

async function deleteInvite(code: string) {
  if (deletingInviteCode.value) return
  deletingInviteCode.value = code
  try {
    const { error } = await api.DELETE('/api/v1/auth/invites/{code}', {
      params: { path: { code } },
    })
    if (error) {
      toast.error('Failed to delete invite')
      return
    }
    invites.value = invites.value.filter((i) => i.code !== code)
    toast.success('Invite removed')
  } catch {
    toast.error('Network error deleting invite')
  } finally {
    deletingInviteCode.value = null
  }
}

const loggingOut = ref(false)

async function handleLogout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await api.POST('/api/v1/auth/logout')
  } catch {
    // clear local state even if offline
  } finally {
    loggingOut.value = false
  }
  emit('update:open', false)
  emit('logout')
}

const mcpEndpoint = computed(() => {
  const base = API_BASE_URL || window.location.origin
  return `${base}/mcp`
})

const mcpSetupPrompt = computed(() => {
  const tok = revealedToken.value || '<YOUR_API_TOKEN>'
  return [
    'Connect the "shared-pool" MCP server using Streamable HTTP transport:',
    `- URL: ${mcpEndpoint.value}`,
    `- Header: Authorization: Bearer ${tok}`,
    'Add it to your MCP configuration and verify by calling list_spaces.',
  ].join('\n')
})

const themeOptions: { id: ThemePreference; label: string }[] = [
  { id: 'system', label: 'System' },
  { id: 'light', label: 'Light' },
  { id: 'dark', label: 'Dark' },
]
</script>

<template>
  <DialogRoot :open="open" @update:open="emit('update:open', $event)">
    <DialogPortal>
      <DialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-modal)] bg-black/35 backdrop-blur-[1px]"
      />
      <DialogContent
        tabindex="-1"
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-modal)] max-h-[85dvh] w-[calc(100vw-24px)] max-w-[460px] -translate-x-1/2 -translate-y-1/2 overflow-y-auto rounded-2xl p-5 focus:outline-none"
        @open-auto-focus.prevent="($event.currentTarget as HTMLElement)?.focus()"
        @close-auto-focus="onCloseAutoFocus"
      >
        <div class="mb-4 flex items-center justify-between">
          <DialogTitle class="text-[15px] font-semibold">Settings</DialogTitle>
          <IconButton label="Close" shortcut="Esc" size="sm" @click="emit('update:open', false)">
            <SolarCloseCircleLinear class="size-4" />
          </IconButton>
        </div>

        <div class="space-y-5">
          <!-- Appearance (3-state in settings per Modern Web Guidance) -->
          <section>
            <h3
              class="mb-2 text-[11px] font-medium uppercase tracking-wider text-[var(--fg-muted)]"
            >
              Appearance
            </h3>
            <div class="grid grid-cols-3 gap-1 rounded-xl bg-[var(--bg-subtle)] p-1">
              <button
                v-for="opt in themeOptions"
                :key="opt.id"
                type="button"
                :aria-pressed="preference === opt.id"
                class="pressable h-7 cursor-pointer rounded-lg text-[12px] font-medium"
                :class="
                  preference === opt.id
                    ? 'sp-active-pill'
                    : 'text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]'
                "
                @click="setTheme(opt.id)"
              >
                {{ opt.label }}
              </button>
            </div>
          </section>

          <!-- AI Enrichment Status -->
          <section v-if="aiStatus">
            <h3
              class="mb-2 text-[11px] font-medium uppercase tracking-wider text-[var(--fg-muted)]"
            >
              Gemini AI Pipeline
            </h3>
            <div
              class="flex items-center justify-between rounded-xl bg-[var(--bg-subtle)] px-3.5 py-2.5 text-[12.5px]"
            >
              <div>
                <div class="font-medium text-[var(--fg-primary)]">
                  {{ aiStatus.configured ? 'Connected' : 'API key not set (.env)' }}
                </div>
                <div class="font-mono text-[11px] text-[var(--fg-muted)]">
                  {{ aiStatus.model || 'gemini-flash-lite-latest' }}
                </div>
              </div>
              <span
                class="rounded-full bg-[var(--bg-surface)] px-2.5 py-0.5 font-mono text-[11px] text-[var(--fg-secondary)] tabular-nums"
              >
                {{ aiStatus.pending_count }} queued
              </span>
            </div>
          </section>

          <!-- API Tokens (MCP / Extension / Bot) -->
          <section>
            <h3
              class="mb-2 flex items-center gap-1.5 text-[11px] font-medium uppercase tracking-wider text-[var(--fg-muted)]"
            >
              <SolarKeyLinear class="size-3.5" />
              <span>API Tokens (MCP & Extensions)</span>
            </h3>

            <form class="flex gap-2" @submit.prevent="createToken">
              <label for="settings-token-name" class="sr-only">API token name</label>
              <input
                id="settings-token-name"
                v-model="newTokenName"
                type="text"
                maxlength="64"
                placeholder="e.g. Antigravity MCP"
                class="sp-field h-9 flex-1 rounded-xl px-3 text-[13px] placeholder:text-[var(--fg-muted)]"
              />
              <button
                type="submit"
                :disabled="loading || !newTokenName.trim()"
                class="pressable sp-active-pill h-9 cursor-pointer rounded-xl px-4 text-[13px] font-medium disabled:opacity-50"
              >
                Create
              </button>
            </form>

            <div
              v-if="revealedToken"
              class="mt-2 flex items-center justify-between gap-2 rounded-lg bg-[var(--accent-tint)] px-2.5 py-2"
            >
              <code class="truncate font-mono text-[11px]">{{ revealedToken }}</code>
              <IconButton
                label="Copy token"
                size="sm"
                @click="copyTextWithToast(revealedToken, 'Copied')"
              >
                <SolarCopyLinear class="size-3.5" />
              </IconButton>
            </div>

            <div v-if="tokens.length > 0" class="mt-2 space-y-1">
              <div
                v-for="tok in tokens"
                :key="tok.id"
                class="flex items-center justify-between rounded-lg bg-[var(--bg-subtle)] px-2.5 py-1.5 text-[12px]"
              >
                <div>
                  <span class="font-medium">{{ tok.name }}</span>
                  <span class="ml-2 font-mono text-[11px] text-[var(--fg-muted)]">
                    {{ tok.prefix }}…
                  </span>
                </div>
                <IconButton
                  :label="`Revoke ${tok.name}`"
                  size="sm"
                  danger
                  @click="tokenToRevoke = tok"
                >
                  <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-3.5" />
                </IconButton>
              </div>
            </div>

            <!-- Universal MCP endpoint & agent setup prompt -->
            <div class="mt-3 space-y-2 rounded-xl bg-[var(--bg-subtle)] p-3">
              <div class="flex items-center justify-between gap-2">
                <div class="min-w-0">
                  <div class="text-[11.5px] font-medium text-[var(--fg-secondary)]">
                    MCP Endpoint (Streamable HTTP)
                  </div>
                  <code class="block truncate font-mono text-[11.5px] text-[var(--fg-primary)]">
                    {{ mcpEndpoint }}
                  </code>
                </div>
                <IconButton
                  label="Copy endpoint URL"
                  size="sm"
                  @click="copyTextWithToast(mcpEndpoint, 'Endpoint URL copied')"
                >
                  <SolarCopyLinear aria-hidden="true" class="size-4" />
                </IconButton>
              </div>

              <div
                class="flex items-center justify-between gap-2 border-t border-[var(--border-hair)] pt-2"
              >
                <span class="text-[12px] text-[var(--fg-secondary)]">
                  Paste setup prompt into any AI agent
                </span>
                <button
                  type="button"
                  class="pressable flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--bg-surface)] px-2.5 text-[12px] font-medium text-[var(--fg-primary)] shadow-[var(--shadow-card)] hover:bg-[var(--bg-hover)]"
                  @click="copyTextWithToast(mcpSetupPrompt, 'Agent setup prompt copied')"
                >
                  <SolarCopyLinear aria-hidden="true" class="size-3.5" />
                  <span>Copy prompt</span>
                </button>
              </div>
            </div>
          </section>

          <!-- Telegram Bot Link Status -->
          <section v-if="user.telegram_linked">
            <h3
              class="mb-2 text-[11px] font-medium uppercase tracking-wider text-[var(--fg-muted)]"
            >
              Telegram Bot
            </h3>
            <div
              class="flex items-center justify-between gap-2 rounded-xl bg-[var(--bg-subtle)] px-3.5 py-2.5 text-[12.5px]"
            >
              <div>
                <div class="font-medium text-[var(--fg-primary)]">Connected</div>
                <div class="text-[11.5px] text-[var(--fg-muted)]">
                  Forward links or photos to your bot DM
                </div>
              </div>
              <button
                type="button"
                :disabled="unlinkingTelegram"
                class="pressable h-8 shrink-0 cursor-pointer rounded-lg bg-[var(--bg-surface)] px-3 text-[12px] font-medium text-[var(--danger)] shadow-[var(--shadow-card)] hover:bg-[var(--danger-tint)] disabled:opacity-50"
                @click="unlinkTelegram"
              >
                {{ unlinkingTelegram ? 'Unlinking…' : 'Unlink' }}
              </button>
            </div>
          </section>

          <!-- Friend Invites (Owner only) -->
          <section v-if="user.role === 'owner'">
            <div class="mb-2 flex items-center justify-between">
              <h3 class="text-[11px] font-medium uppercase tracking-wider text-[var(--fg-muted)]">
                Friend Invites
              </h3>
              <button
                type="button"
                :disabled="creatingInvite"
                class="pressable cursor-pointer rounded-md bg-[var(--bg-subtle)] px-2.5 py-1 text-[11.5px] font-medium hover:bg-[var(--bg-hover)] disabled:opacity-50"
                @click="createInvite"
              >
                {{ creatingInvite ? 'Generating…' : 'Generate link' }}
              </button>
            </div>
            <div v-if="invites.length > 0" class="space-y-1">
              <div
                v-for="inv in invites.slice(0, 8)"
                :key="inv.code"
                class="flex items-center justify-between rounded-lg bg-[var(--bg-subtle)] px-2.5 py-1.5 text-[12px]"
              >
                <code class="font-mono text-[11.5px]">{{ inv.code }}</code>
                <div class="flex items-center gap-1">
                  <span class="mr-1 text-[11px] text-[var(--fg-muted)]">
                    {{ inviteStatus(inv) }}
                  </span>
                  <IconButton
                    v-if="inviteStatus(inv) === 'Active'"
                    label="Copy invite link"
                    size="sm"
                    @click="copyTextWithToast(inviteLink(inv.code), 'Invite link copied')"
                  >
                    <SolarCopyLinear aria-hidden="true" class="size-3.5" />
                  </IconButton>
                  <IconButton
                    label="Delete invite"
                    size="sm"
                    danger
                    :disabled="deletingInviteCode === inv.code"
                    @click="deleteInvite(inv.code)"
                  >
                    <SolarTrashBinMinimalisticLinear aria-hidden="true" class="size-3.5" />
                  </IconButton>
                </div>
              </div>
              <p v-if="invites.length > 8" class="px-1 pt-0.5 text-[11px] text-[var(--fg-muted)]">
                Showing 8 of {{ invites.length }} invites
              </p>
            </div>
          </section>

          <!-- Account -->
          <section
            class="flex items-center justify-between gap-3 border-t border-[var(--border-hair)] pt-4"
          >
            <div class="min-w-0 flex-1 text-[12px]">
              <form
                v-if="editingName"
                class="flex h-8 items-center gap-1.5"
                @submit.prevent="saveDisplayName"
              >
                <label for="settings-display-name" class="sr-only">Display name</label>
                <input
                  id="settings-display-name"
                  ref="nameInputRef"
                  v-model="nameDraft"
                  type="text"
                  maxlength="64"
                  required
                  class="sp-field h-8 min-w-0 flex-1 rounded-lg px-2.5 text-[12.5px] font-medium"
                  @keydown.esc.stop="editingName = false"
                />
                <button
                  type="submit"
                  :disabled="savingName || !nameDraft.trim()"
                  class="pressable sp-active-pill h-8 shrink-0 cursor-pointer rounded-lg px-2.5 text-[12px] font-medium disabled:opacity-50"
                >
                  {{ savingName ? '…' : 'Save' }}
                </button>
              </form>
              <div v-else class="flex h-8 items-center gap-1">
                <span class="truncate font-medium">{{ user.display_name }}</span>
                <IconButton label="Rename account" size="sm" @click="startEditName">
                  <SolarPenLinear aria-hidden="true" class="size-3.5" />
                </IconButton>
              </div>
              <div class="truncate text-[var(--fg-muted)]">{{ user.email }}</div>
            </div>
            <button
              type="button"
              class="pressable flex h-8 shrink-0 cursor-pointer items-center gap-1.5 rounded-lg bg-[var(--bg-subtle)] px-3 text-[12px] font-medium text-[var(--fg-secondary)] hover:bg-[var(--danger-tint)] hover:text-[var(--danger)]"
              @click="handleLogout"
            >
              <SolarLogout2Linear class="size-3.5" />
              <span>Sign out</span>
            </button>
          </section>
        </div>
      </DialogContent>
    </DialogPortal>
  </DialogRoot>

  <!-- Safe confirmation before revoking an active API token -->
  <AlertDialogRoot
    :open="tokenToRevoke !== null"
    @update:open="(v) => !v && !revoking && (tokenToRevoke = null)"
  >
    <AlertDialogPortal>
      <AlertDialogOverlay
        class="sp-backdrop fixed inset-0 z-[var(--z-popover)] bg-black/45 backdrop-blur-[1px]"
      />
      <AlertDialogContent
        class="sp-overlay sp-modal-content fixed top-1/2 left-1/2 z-[var(--z-popover)] w-[calc(100vw-32px)] max-w-[380px] -translate-x-1/2 -translate-y-1/2 rounded-2xl p-5"
        @escape-key-down="revoking && $event.preventDefault()"
      >
        <AlertDialogTitle class="text-[16px] font-semibold text-balance">
          Revoke "{{ tokenToRevoke?.name }}"?
        </AlertDialogTitle>
        <AlertDialogDescription class="mt-1.5 text-[13.5px] text-[var(--fg-secondary)] text-pretty">
          Any MCP client or browser extension using this token will immediately lose access.
        </AlertDialogDescription>
        <div class="mt-5 flex justify-end gap-2">
          <AlertDialogCancel
            :disabled="revoking"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--bg-subtle)] px-4 text-[13px] font-medium text-[var(--fg-primary)] hover:bg-[var(--bg-hover)] disabled:opacity-50"
          >
            Cancel
          </AlertDialogCancel>
          <AlertDialogAction
            :disabled="revoking"
            class="pressable h-9 cursor-pointer rounded-xl bg-[var(--danger-solid)] px-4 text-[13px] font-medium text-white disabled:opacity-50"
            @click.prevent="confirmRevokeToken"
          >
            {{ revoking ? 'Revoking…' : 'Revoke token' }}
          </AlertDialogAction>
        </div>
      </AlertDialogContent>
    </AlertDialogPortal>
  </AlertDialogRoot>
</template>
