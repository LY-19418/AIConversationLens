import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vite';

/**
 * Content Script 必须是单文件 IIFE：MV3 的 content_scripts 不支持 ESM。
 * 与主构建分开执行（npm run build 里两次 vite build），所以 emptyOutDir 必须为 false。
 */
export default defineConfig({
  base: './',
  publicDir: false,
  build: {
    outDir: 'dist',
    emptyOutDir: false,
    target: 'chrome116',
    sourcemap: false,
    lib: {
      entry: fileURLToPath(new URL('./src/content/index.ts', import.meta.url)),
      formats: ['iife'],
      name: 'ACLContent',
      fileName: () => 'content.js',
    },
  },
});
