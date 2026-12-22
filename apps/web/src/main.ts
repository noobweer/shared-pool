import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import { createPinia } from 'pinia'
import { createApp } from 'vue'
import 'vue-sonner/style.css'
import App from './App.vue'
import './styles/main.css'

function isNonRetryableError(err: unknown): boolean {
  const status = (err as { status?: number } | null)?.status
  return status === 400 || status === 401 || status === 403 || status === 404 || status === 422
}

const app = createApp(App)

app.use(createPinia())
app.use(VueQueryPlugin, {
  queryClient: new QueryClient({
    defaultOptions: {
      queries: {
        staleTime: 15_000,
        refetchOnWindowFocus: true,
        retry: (failureCount, error) => !isNonRetryableError(error) && failureCount < 2,
      },
    },
  }),
})

app.mount('#app')
