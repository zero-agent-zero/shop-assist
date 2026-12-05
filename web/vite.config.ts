import { defineConfig } from 'vite'

// In development, run the Go API on :3000 and open Vite on :5173. Set
// PUBLIC_ORIGIN=http://127.0.0.1:5173 for the API so browser mutations pass
// the same-origin check.
export default defineConfig({
  build: { outDir: 'app/dist' },
  server: {
    host: '127.0.0.1',
    port: 5173,
    proxy: {
      '/api': 'http://127.0.0.1:3000',
      '/mcp': 'http://127.0.0.1:3000',
    },
  },
})
