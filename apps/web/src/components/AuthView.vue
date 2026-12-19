<script setup lang="ts">
import type { User } from '@shared-pool/api-client'
import { computed, ref } from 'vue'
import AuthShowcase from '@/components/auth/AuthShowcase.vue'
import BrandLogo from '@/components/ui/BrandLogo.vue'
import { useTheme } from '@/composables/useTheme'
import { api } from '@/lib/api'
import SolarEyeClosedLinear from '~icons/solar/eye-closed-linear'
import SolarEyeLinear from '~icons/solar/eye-linear'
import SolarMoonLinear from '~icons/solar/moon-linear'
import SolarSun2Linear from '~icons/solar/sun-2-linear'

const props = defineProps<{
  initialized: boolean
}>()

const emit = defineEmits<{
  authenticated: [user: User]
}>()

const { resolvedTheme, toggleTheme } = useTheme()

const initialInvite =
  typeof window !== 'undefined'
    ? (new URLSearchParams(window.location.search).get('invite')?.trim() ?? '')
    : ''

const mode = ref<'setup' | 'login' | 'invite'>(
  !props.initialized ? 'setup' : initialInvite ? 'invite' : 'login',
)
const email = ref('')
const password = ref('')
const showPassword = ref(false)
const displayName = ref('')
const inviteCode = ref(initialInvite)
const loading = ref(false)
const error = ref('')

const heading = computed(() => {
  if (mode.value === 'setup') return 'Initialize Shared Pool'
  if (mode.value === 'invite') return 'Join Shared Pool'
  return 'Welcome back'
})

const subheading = computed(() => {
  if (mode.value === 'setup') return 'Create the owner account and default reference spaces.'
  if (mode.value === 'invite') return 'Use your invite code to create a member account.'
  return 'Sign in to your visual reference vault.'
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

function toggleMode() {
  mode.value = mode.value === 'login' ? 'invite' : 'login'
  error.value = ''
}
</script>

<template>
  <main class="grid min-h-dvh w-full bg-[var(--bg-canvas)] lg:grid-cols-[minmax(420px,46%)_1fr]">
    <!-- Left column: calm, borderless auth panel -->
    <div class="flex min-h-dvh flex-col justify-between px-6 py-6 sm:px-10 lg:px-12 lg:py-8">
      <!-- Header: brand + theme toggle -->
      <header class="flex items-center justify-between">
        <div class="flex items-center gap-2.5">
          <div
            class="flex size-8 items-center justify-center rounded-xl bg-[var(--bg-subtle)] text-[var(--brand-mark)]"
          >
            <BrandLogo class="size-5" />
          </div>
          <span class="text-[14px] font-semibold tracking-tight text-[var(--fg-primary)]">
            Shared Pool
          </span>
        </div>

        <button
          type="button"
          class="pressable flex size-8 cursor-pointer items-center justify-center rounded-lg text-[var(--fg-secondary)] hover:bg-[var(--bg-subtle)] hover:text-[var(--fg-primary)]"
          :aria-label="resolvedTheme === 'dark' ? 'Switch to light theme' : 'Switch to dark theme'"
          @click="toggleTheme"
        >
          <SolarSun2Linear v-if="resolvedTheme === 'dark'" class="size-4" aria-hidden="true" />
          <SolarMoonLinear v-else class="size-4" aria-hidden="true" />
        </button>
      </header>

      <!-- Centered form -->
      <div class="mx-auto my-auto w-full max-w-[360px] py-10">
        <div class="mb-7 space-y-1.5">
          <h1 class="text-[26px] font-semibold tracking-tight leading-[1.18] text-balance">
            {{ heading }}
          </h1>
          <p class="text-[13.5px] text-[var(--fg-secondary)] text-pretty">
            {{ subheading }}
          </p>
        </div>

        <form class="space-y-4" @submit.prevent="submit">
          <div v-if="mode === 'invite'">
            <label
              for="auth-invite"
              class="mb-1.5 block text-[12.5px] font-medium text-[var(--fg-secondary)]"
            >
              Invite code
            </label>
            <input
              id="auth-invite"
              v-model="inviteCode"
              name="invite_code"
              type="text"
              required
              autocomplete="off"
              spellcheck="false"
              enterkeyhint="next"
              placeholder="a8k2m9p4x1"
              class="sp-field h-10 w-full rounded-xl px-3.5 font-mono text-[13.5px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div v-if="mode !== 'login'">
            <label
              for="auth-name"
              class="mb-1.5 block text-[12.5px] font-medium text-[var(--fg-secondary)]"
            >
              Name
            </label>
            <input
              id="auth-name"
              v-model="displayName"
              name="name"
              type="text"
              required
              autocomplete="name"
              enterkeyhint="next"
              placeholder="Alex"
              class="sp-field h-10 w-full rounded-xl px-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div>
            <label
              for="auth-email"
              class="mb-1.5 block text-[12.5px] font-medium text-[var(--fg-secondary)]"
            >
              Email
            </label>
            <input
              id="auth-email"
              v-model="email"
              name="email"
              type="email"
              required
              autocomplete="username"
              spellcheck="false"
              enterkeyhint="next"
              placeholder="you@domain.com"
              class="sp-field h-10 w-full rounded-xl px-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
            />
          </div>

          <div>
            <label
              for="auth-password"
              class="mb-1.5 block text-[12.5px] font-medium text-[var(--fg-secondary)]"
            >
              Password
            </label>
            <div class="relative">
              <input
                id="auth-password"
                v-model="password"
                name="password"
                :type="showPassword ? 'text' : 'password'"
                required
                :minlength="mode === 'login' ? 1 : 8"
                :autocomplete="mode === 'login' ? 'current-password' : 'new-password'"
                enterkeyhint="done"
                placeholder="••••••••"
                class="sp-field h-10 w-full rounded-xl pr-10 pl-3.5 text-[14px] placeholder:text-[var(--fg-muted)]"
              />
              <button
                type="button"
                class="absolute top-1/2 right-1.5 flex size-7 -translate-y-1/2 cursor-pointer items-center justify-center rounded-lg text-[var(--fg-muted)] hover:bg-[var(--bg-hover)] hover:text-[var(--fg-primary)]"
                :aria-label="showPassword ? 'Hide password' : 'Show password'"
                :aria-pressed="showPassword"
                @click="showPassword = !showPassword"
              >
                <SolarEyeClosedLinear v-if="showPassword" class="size-4" aria-hidden="true" />
                <SolarEyeLinear v-else class="size-4" aria-hidden="true" />
              </button>
            </div>
          </div>

          <p
            v-if="error"
            role="alert"
            class="rounded-xl bg-[var(--danger-tint)] px-3.5 py-2.5 text-[12.5px] text-[var(--danger)]"
          >
            {{ error }}
          </p>

          <button
            type="submit"
            :disabled="loading"
            class="pressable sp-active-pill mt-1 flex h-10 w-full cursor-pointer items-center justify-center rounded-xl text-[13.5px] font-medium disabled:opacity-50"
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

        <div v-if="initialized" class="mt-5 text-center text-[13px] text-[var(--fg-secondary)]">
          <span>{{ mode === 'login' ? 'Have an invite code?' : 'Already have an account?' }}</span>
          <button
            type="button"
            class="ml-1.5 cursor-pointer font-medium text-[var(--fg-primary)] underline-offset-4 hover:underline"
            @click="toggleMode"
          >
            {{ mode === 'login' ? 'Join pool' : 'Sign in' }}
          </button>
        </div>
      </div>

      <!-- Quiet footer: GitHub + access contact -->
      <footer
        class="flex flex-wrap items-center justify-between gap-3 text-[12px] text-[var(--fg-muted)]"
      >
        <div class="flex items-center gap-3">
          <a
            href="https://github.com/noobweer/shared-pool"
            target="_blank"
            rel="noopener noreferrer"
            class="inline-flex items-center gap-1.5 transition-colors hover:text-[var(--fg-primary)]"
          >
            <svg class="size-3.5" viewBox="0 0 24 24" fill="currentColor" aria-hidden="true">
              <path
                d="M12 2C6.477 2 2 6.484 2 12.017c0 4.425 2.865 8.18 6.839 9.504.5.092.682-.217.682-.483 0-.237-.008-.868-.013-1.703-2.782.605-3.369-1.343-3.369-1.343-.454-1.158-1.11-1.466-1.11-1.466-.908-.62.069-.608.069-.608 1.003.07 1.53 1.032 1.53 1.032.892 1.53 2.341 1.088 2.91.832.092-.647.35-1.088.636-1.338-2.22-.253-4.555-1.113-4.555-4.951 0-1.093.39-1.988 1.029-2.688-.103-.253-.446-1.272.098-2.65 0 0 .84-.27 2.75 1.026A9.564 9.564 0 0 1 12 6.844a9.59 9.59 0 0 1 2.504.337c1.909-1.296 2.747-1.027 2.747-1.027.546 1.379.202 2.398.1 2.651.64.7 1.028 1.595 1.028 2.688 0 3.848-2.339 4.695-4.566 4.943.359.309.678.92.678 1.855 0 1.338-.012 2.419-.012 2.747 0 .268.18.58.688.482A10.02 10.02 0 0 0 22 12.017C22 6.484 17.522 2 12 2Z"
              />
            </svg>
            <span>GitHub</span>
          </a>
          <span aria-hidden="true">·</span>
          <a
            href="https://t.me/noobweer"
            target="_blank"
            rel="noopener noreferrer"
            class="transition-colors hover:text-[var(--fg-primary)]"
          >
            Need access? Contact @noobweer
          </a>
        </div>
      </footer>
    </div>

    <!-- Right column: framed interactive showcase (desktop) -->
    <div class="hidden p-3.5 lg:flex xl:p-4">
      <AuthShowcase />
    </div>
  </main>
</template>
