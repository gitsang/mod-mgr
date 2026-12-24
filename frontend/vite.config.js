import { defineConfig } from 'vite';
import { svelte } from '@sveltejs/vite-plugin-svelte';

// 构建产物直接输出到 Go 后端的 web/ 目录，由 go:embed 打包进 exe。
export default defineConfig({
  plugins: [svelte()],
  base: './',
  build: {
    outDir: '../backend/web',
    emptyOutDir: true
  },
  server: {
    proxy: {
      '/api': 'http://127.0.0.1:8787'
    }
  }
});
