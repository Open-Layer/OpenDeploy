import tailwindcss from '@tailwindcss/vite'
import react from '@vitejs/plugin-react'
import { defineConfig } from 'vite'

// During development, Vite serves the interface and forwards the API to the
// binary. The binary serves plain HTTP on the local address for this:
//
//   OPENDEPLOY_TLS=off OPENDEPLOY_LISTEN=127.0.0.1:9700 go run ./cmd/opendeploy
const api = process.env.OPENDEPLOY_DEV_API ?? 'http://127.0.0.1:9700'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],
  build: {
    // The binary embeds this directory. See apps/server/internal/webui.
    outDir: '../server/internal/webui/dist',
    emptyOutDir: true,
  },
  server: {
    port: 5173,
    strictPort: true,
    proxy: {
      '/api': { target: api, ws: true },
    },
  },
})
