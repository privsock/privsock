// Demo build of the real interface, for the website screenshots
// (website/screenshots/capture.sh): frontend/demo/index.html starts
// frontend/src/main.tsx with @wailsio/runtime replaced by frontend/demo/runtime.ts,
// whose Call.ByName answers the generated bindings from a fictional backend
// (frontend/demo/backend.ts). Separate from vite.config.ts: the application
// build, `npm run build` and vitest do not see any of it.
//
//   npx vite --config vite.demo.config.ts                 # http://localhost:5199/?demo=home&theme=dark
//   npx vite build --config vite.demo.config.ts --outDir /tmp/privsock-demo
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';
import react from '@vitejs/plugin-react';

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  root: here('./demo'),
  base: './',
  publicDir: false,
  plugins: [react()],
  resolve: {
    alias: [
      // Exactly the package (its "cancellable" sub-path stays the real one, used by the stub).
      { find: /^@wailsio\/runtime$/, replacement: here('./demo/runtime.ts') },
    ],
  },
  server: { port: 5199, strictPort: true, fs: { allow: [here('.')] } },
  build: {
    outDir: here('./node_modules/.privsock-demo'),
    emptyOutDir: true,
    chunkSizeWarningLimit: 4000,
    // psm-gateway.html: the fictional HTML5 gateway page of the PSM scene.
    rollupOptions: { input: { index: here('./demo/index.html'), psm: here('./demo/psm-gateway.html') } },
  },
});
