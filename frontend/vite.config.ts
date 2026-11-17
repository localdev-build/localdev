import { defineConfig, type Plugin } from 'vite'
import react from '@vitejs/plugin-react'
import fs from 'fs'
import path from 'path'
import tailwindcss from '@tailwindcss/vite'

const outDir = path.resolve(__dirname, '..', 'build')

// emptyOutDir wipes build/ on every build, including the tracked build/.gitkeep. Go needs that
// file: `//go:embed build/*` in main.go doesn't compile if build/ is empty, e.g. on a fresh
// clone where the UI hasn't been built yet. Recreate it after each build.
function keepGitkeep(): Plugin {
  return {
    name: 'keep-gitkeep',
    apply: 'build',
    closeBundle() {
      fs.writeFileSync(path.join(outDir, '.gitkeep'), '')
    },
  }
}

// https://vite.dev/config/
export default defineConfig({
  plugins: [react(), tailwindcss(), keepGitkeep()],
  // In development the UI runs on Vite's port; forward API calls to ldev so the browser sees a
  // single origin (ldev deliberately sends no CORS headers). Override with LDEV_SERVER=host:port.
  server: {
    proxy: {
      '/api': { target: `http://${process.env.LDEV_SERVER ?? 'localhost:2345'}` },
      '/stream': { target: `ws://${process.env.LDEV_SERVER ?? 'localhost:2345'}`, ws: true },
    },
  },
  build: {
    outDir,
    emptyOutDir: true,
  },
  resolve: {
    alias: {
      '@': path.resolve(__dirname, 'src'),
    },
  },
})
