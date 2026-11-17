import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'
import tailwindcss from '@tailwindcss/vite'

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss()],
  // In development the UI runs on Vite's port; forward API calls to ldev so the browser sees a
  // single origin (ldev deliberately sends no CORS headers). Override with LDEV_SERVER=host:port.
  server: {
    proxy: {
      '/api': { target: `http://${process.env.LDEV_SERVER ?? 'localhost:2345'}` },
      '/stream': { target: `ws://${process.env.LDEV_SERVER ?? 'localhost:2345'}`, ws: true },
    },
  },
  build: {
    outDir: path.resolve(__dirname, '..', 'build'),
    emptyOutDir: true,
  },
  resolve: {
    alias: {
      '@': path.resolve(__dirname, 'src'),
    },
  },
})
