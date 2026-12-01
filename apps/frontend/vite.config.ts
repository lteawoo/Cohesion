import { defineConfig } from 'vite'
import react from '@vitejs/plugin-react-swc'
import { viteStaticCopy } from 'vite-plugin-static-copy'
import path from 'path'

export default defineConfig({
  plugins: [
    react(),
    viteStaticCopy({
      targets: [
        ...['cmaps', 'iccs', 'standard_fonts', 'wasm'].map((directory) => ({
          src: [
            `node_modules/pdfjs-dist/${directory}/*`,
            '!**/*quickjs*',
            '!**/*QUICKJS*',
          ],
          dest: `pdfjs/${directory}`,
          rename: { stripBase: true as const },
        })),
        {
          src: 'node_modules/pdfjs-dist/LICENSE',
          dest: 'pdfjs',
          rename: { stripBase: true },
        },
      ],
    }),
  ],
  base: '/',
  resolve: {
    alias: {
      '@': path.resolve(__dirname, './src'),
    },
  },
  build: {
    outDir: 'dist',
    emptyOutDir: true,
  },
  server: {
    host: true,
    port: 5173,
    proxy: {
      '/api': {
        target: 'http://localhost:3000',
        changeOrigin: true,
      },
    },
  },
})
