import { readFileSync } from 'node:fs';
import { fileURLToPath } from 'node:url';
import { defineConfig, type Plugin } from 'vite';

/**
 * manifest.json 以扩展根目录为唯一事实来源（docs/03 3.3），
 * 构建时原样复制到 dist，避免维护两份。
 */
function copyManifest(): Plugin {
  return {
    name: 'acl-copy-manifest',
    apply: 'build',
    generateBundle() {
      const manifestPath = fileURLToPath(new URL('./manifest.json', import.meta.url));
      this.emitFile({
        type: 'asset',
        fileName: 'manifest.json',
        source: readFileSync(manifestPath, 'utf8'),
      });
    },
  };
}

export default defineConfig({
  base: './',
  publicDir: false,
  plugins: [copyManifest()],
  build: {
    outDir: 'dist',
    emptyOutDir: true,
    target: 'chrome116',
    sourcemap: false,
    rollupOptions: {
      input: {
        popup: fileURLToPath(new URL('./popup.html', import.meta.url)),
        options: fileURLToPath(new URL('./options.html', import.meta.url)),
        onboarding: fileURLToPath(new URL('./onboarding.html', import.meta.url)),
        background: fileURLToPath(new URL('./src/background/index.ts', import.meta.url)),
      },
      output: {
        entryFileNames: (chunk) => (chunk.name === 'background' ? 'background.js' : 'assets/[name]-[hash].js'),
        chunkFileNames: 'assets/[name]-[hash].js',
        assetFileNames: 'assets/[name]-[hash][extname]',
      },
    },
  },
});
