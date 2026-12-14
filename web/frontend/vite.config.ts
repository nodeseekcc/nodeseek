import { defineConfig } from 'vite'

// Built files are served by the Go server from /static/next/; it reads
// .vite/manifest.json to map entries to their hashed names.
export default defineConfig({
  base: '/static/next/',
  build: {
    outDir: '../public/static/next',
    emptyOutDir: true,
    manifest: true,
    target: 'es2020',
    cssCodeSplit: true,
    rollupOptions: {
      input: { main: 'src/main.ts' },
    },
  },
})
