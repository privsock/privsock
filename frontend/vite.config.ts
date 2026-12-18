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
    // npm run coverage: text summary per file plus an HTML report in coverage/.
    coverage: {
      provider: 'v8',
      include: ['src/**/*.{ts,tsx}'],
      exclude: ['src/**/*.test.{ts,tsx}', 'src/test/**', 'src/test-setup.ts', 'src/testText.ts', 'src/main.tsx', 'src/vite-env.d.ts'],
      reporter: ['text', 'html', 'json-summary'],
    },
  },
})
