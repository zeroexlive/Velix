import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// Three separate builds (public/trader, admin, support) sharing tokens,
// locale registry and components, per MASTER-PROMPT.md §2. In production
// admin/support are served from separate hostnames behind an access
// gateway; this config only guarantees entry separation.
export default defineConfig({
  plugins: [vue(), tailwindcss()],
  server: {
    // Dev only: API runs separately (go run ./cmd/api or docker compose).
    proxy: {
      '/api': 'http://127.0.0.1:8080',
      '/staff': 'http://127.0.0.1:8080',
      '/healthz': 'http://127.0.0.1:8080',
      '/readyz': 'http://127.0.0.1:8080',
    },
  },
  build: {
    rollupOptions: {
      input: {
        trader: 'trader/index.html',
        admin: 'admin/index.html',
        support: 'support/index.html',
      },
    },
  },
})
