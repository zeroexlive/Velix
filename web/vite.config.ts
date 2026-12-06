import { defineConfig } from 'vite'
import vue from '@vitejs/plugin-vue'
import tailwindcss from '@tailwindcss/vite'

// Three separate builds (public/trader, admin, support) sharing tokens,
// locale registry and components, per MASTER-PROMPT.md §2. In production
// admin/support are served from separate hostnames behind an access
// gateway; this config only guarantees entry separation.
export default defineConfig({
  plugins: [vue(), tailwindcss()],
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
