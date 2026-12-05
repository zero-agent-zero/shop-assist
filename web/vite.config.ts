import { defineConfig } from 'vite'

// In development, run the Go API on :3000 and open Vite on :5173. Set
// PUBLIC_ORIGIN=http://127.0.0.1:5173 for the API so browser mutations pass
// the same-origin check. In Docker (`make docker-dev`) VITE_HOST and
// API_PROXY_TARGET point Vite at the api container instead.
const api = process.env.API_PROXY_TARGET ?? 'http://127.0.0.1:3000'

export default defineConfig({
  build: { outDir: 'app/dist' },
  server: {
    host: process.env.VITE_HOST ?? '127.0.0.1',
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': api,
      '/mcp': api,
    },
  },
})
