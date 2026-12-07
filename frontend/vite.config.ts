/// <reference types="vitest/config" />
import {defineConfig} from 'vite'
import react from '@vitejs/plugin-react'

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react()],
  test: {
    // jsdom: the modules under test use document / navigator.
    environment: 'jsdom',
    include: ['src/**/*.test.{ts,tsx}'],
    // Clears the Wails runtime's polling interval after each file (see the file).
    setupFiles: ['src/test-setup.ts'],
    restoreMocks: true,
  },
})
