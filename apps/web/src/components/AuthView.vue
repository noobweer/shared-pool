<script setup lang="ts">
import type { User } from '@shared-pool/api-client'
import { computed, ref } from 'vue'
import BrandLogo from '@/components/ui/BrandLogo.vue'
import { api } from '@/lib/api'

const props = defineProps<{
  initialized: boolean
}>()

const emit = defineEmits<{
  authenticated: [user: User]
}>()

const initialInvite =
  typeof window !== 'undefined'
    ? (new URLSearchParams(window.location.search).get('invite')?.trim() ?? '')
    : ''

const mode = ref<'setup' | 'login' | 'invite'>(
  !props.initialized ? 'setup' : initialInvite ? 'invite' : 'login',
)
const email = ref('')
const password = ref('')
const displayName = ref('')
const inviteCode = ref(initialInvite)
const loading = ref(false)
const error = ref('')

const heading = computed(() => {
  if (mode.value === 'setup') return 'Initialize Shared Pool'
  if (mode.value === 'invite') return 'Join with an invite'
  return 'Sign in to Shared Pool'
})

const subheading = computed(() => {
  if (mode.value === 'setup') return 'Create the owner account and default reference spaces.'
  if (mode.value === 'invite') return 'Enter your invite code to create an account.'
  return 'Your personal visual reference vault.'
})

async function submit() {
  error.value = ''
  loading.value = true
  try {
    if (mode.value === 'setup') {
      const { data, error: err } = await api.POST('/api/v1/auth/setup', {
        body: {
          email: email.value.trim(),
          password: password.value,
          display_name: displayName.value.trim() || 'Owner',
        },
      })
      if (err || !data) {
        error.value = (err as { detail?: string })?.detail || 'Setup failed'
        return
      }
      if (initialInvite && typeof window !== 'undefined') {
        window.history.replaceState({}, '', window.location.pathname)
      }
      emit('authenticated', data.user)
    } else if (mode.value === 'invite') {
      const { data, error: err } = await api.POST('/api/v1/auth/register', {
        body: {
          invite_code: inviteCode.value.trim(),
          email: email.value.trim(),
          password: password.value,
          display_name: displayName.value.trim() || 'Member',
        },
      })
      if (err || !data) {
        error.value = (err as { detail?: string })?.detail || 'Registration failed'
        return
      }
      if (initialInvite && typeof window !== 'undefined') {
        window.history.replaceState({}, '', window.location.pathname)
      }
      emit('authenticated', data.user)
    } else {
      const { data, error: err } = await api.POST('/api/v1/auth/login', {
        body: {
          email: email.value.trim(),
          password: password.value,
        },
      })
      if (err || !data) {
        error.value = (err as { detail?: string })?.detail || 'Invalid credentials'
        return
      }
      if (initialInvite && typeof window !== 'undefined') {
        window.history.replaceState({}, '', window.location.pathname)
      }
      emit('authenticated', data.user)
    }
  } catch {
    error.value = 'Cannot reach server. Check your connection and try again.'
  } finally {
    loading.value = false
  }
}
</script>

<template>
  <main class="flex min-h-dvh items-center justify-center px-4 py-10">
    <div class="sp-surface sp-squircle w-full max-w-[360px] rounded-2xl p-6">
      <div class="mb-6 flex items-center gap-2.5">
        <div
          class="flex size-9 items-center justify-center rounded-xl bg-[var(--bg-subtle)] text-[var(--brand-mark)]"
        >
          <BrandLogo class="size-6" />
        </div>
        <div>
          <h1 class="text-[15px] font-semibold tracking-tight text-balance">
            {{ heading }}
          </h1>
          <p class="text-[12px] text-[var(--fg-secondary)] text-pretty">
            {{ subheading }}
          </p>
        </div>
      </div>

      <form class="space-y-3.5" @submit.prevent="submit">
        <div v-if="mode === 'invite'">
          <label
            for="auth-invite"
            class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
          >
            Invite code
          </label>
          <input
            id="auth-invite"
            v-model="inviteCode"
            type="text"
            required
            autocomplete="off"
            placeholder="a8k2m9p4x1"
            class="sp-field h-10 w-full rounded-xl px-3.5 font-mono text-[13.5px] placeholder:text-[var(--fg-muted)]"
          />
        </div>

        <div v-if="mode !== 'login'">
          <label
            for="auth-name"
            class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
          >
            Name
          </label>
          <input
            id="auth-name"
            v-model="displayName"
            type="text"
            required
            autocomplete="name"
            placeholder="Alex"
            class="sp-field h-10 w-full rounded-xl px-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
          />
        </div>

        <div>
          <label
            for="auth-email"
            class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
          >
            Email
          </label>
          <input
            id="auth-email"
            v-model="email"
            type="email"
            required
            autocomplete="email"
            placeholder="you@domain.com"
            class="sp-field h-10 w-full rounded-xl px-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
          />
        </div>

        <div>
          <label
            for="auth-password"
            class="mb-1.5 block text-[12px] font-medium text-[var(--fg-secondary)]"
          >
            Password
          </label>
          <input
            id="auth-password"
            v-model="password"
            type="password"
            required
            :minlength="mode === 'login' ? 1 : 8"
            :autocomplete="mode === 'login' ? 'current-password' : 'new-password'"
            placeholder="••••••••"
            class="sp-field h-10 w-full rounded-xl px-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
          />
        </div>

        <p
          v-if="error"
          role="alert"
          class="rounded-lg bg-[var(--danger-tint)] px-3 py-2 text-[12px] text-[var(--danger)]"
        >
          {{ error }}
        </p>

        <button
          type="submit"
          :disabled="loading"
          class="pressable sp-active-pill mt-2 flex h-9 w-full cursor-pointer items-center justify-center rounded-lg text-[13px] font-medium disabled:opacity-50"
        >
          {{
            loading
              ? 'Working…'
              : mode === 'setup'
                ? 'Create pool'
                : mode === 'invite'
                  ? 'Join pool'
                  : 'Sign in'
          }}
        </button>
      </form>

      <div
        v-if="initialized"
        class="mt-4 flex justify-center border-t border-[var(--border-hair)] pt-3"
      >
        <button
          type="button"
          class="cursor-pointer text-[12px] text-[var(--fg-secondary)] hover:text-[var(--fg-primary)]"
          @click="
            mode = mode === 'login' ? 'invite' : 'login';
            error = ''
          "
        >
          {{ mode === 'login' ? 'Create account with an invite' : 'Back to sign in' }}
        </button>
      </div>
    </div>
  </main>
</template>
