import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react'
import path from 'path'

const JS_BUILD_TARGET = 'es2020'
const LEGACY_BROWSER_TARGETS = ['chrome83', 'edge83', 'firefox78', 'safari14']
const DEV_API_TARGET = process.env.SKILLHUB_DEV_API_TARGET ?? 'http://localhost:8080'
const DEV_WEB_PORT = Number(process.env.SKILLHUB_DEV_WEB_PORT ?? '3000')

export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  build: {
    target: JS_BUILD_TARGET,
    cssTarget: LEGACY_BROWSER_TARGETS,
  },
  optimizeDeps: {
    esbuildOptions: {
      target: JS_BUILD_TARGET,
    },
  },
  test: {
    exclude: ['**/node_modules/**', '**/e2e/**'],
    testTimeout: 30000,
    hookTimeout: 30000,
  },
  server: {
    port: DEV_WEB_PORT,
    watch: {
      usePolling: true,
      interval: 150,
    },
    proxy: {
      '/api': {
        target: DEV_API_TARGET,
        changeOrigin: true,
      },
      '/oauth2': {
        target: DEV_API_TARGET,
        changeOrigin: true,
      },
    },
  },
})
