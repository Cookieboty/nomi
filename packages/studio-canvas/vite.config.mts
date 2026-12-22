import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

import react from '@vitejs/plugin-react';
import { defineConfig } from 'vite';

const here = path.dirname(fileURLToPath(import.meta.url));

function emitPluginBundleAssets() {
  return {
    name: 'emit-nomiplugin-bundle-assets',
    closeBundle() {
      const distRoot = path.join(here, 'dist');
      const uiRoot = path.join(distRoot, 'ui');
      fs.mkdirSync(distRoot, { recursive: true });
      fs.copyFileSync(path.join(here, 'manifest.json'), path.join(distRoot, 'manifest.json'));
      fs.copyFileSync(path.join(here, 'icon.svg'), path.join(distRoot, 'icon.svg'));

      const indexPath = path.join(uiRoot, 'index.html');
      if (!fs.existsSync(indexPath)) return;
      let html = fs.readFileSync(indexPath, 'utf8');
      const inlinedFiles = new Set<string>();

      html = html.replace(
        /<link\b[^>]*\brel=["']stylesheet["'][^>]*\bhref=["']\.\/(assets\/[^"']+\.css)["'][^>]*>/gi,
        (_match, rel: string) => {
          const filePath = path.join(uiRoot, rel);
          const css = fs.readFileSync(filePath, 'utf8').replace(/<\/style/gi, '<\\/style');
          inlinedFiles.add(filePath);
          return `<style>\n${css}\n</style>`;
        },
      );

      html = html.replace(
        /<script\b[^>]*\btype=["']module["'][^>]*\bsrc=["']\.\/(assets\/[^"']+\.js)["'][^>]*><\/script>/gi,
        (_match, rel: string) => {
          const filePath = path.join(uiRoot, rel);
          const js = fs.readFileSync(filePath, 'utf8').replace(/<\/script/gi, '<\\/script');
          inlinedFiles.add(filePath);
          return `<script type="module">\n${js}\n</script>`;
        },
      );

      if (/(?:src|href)=["']\.\/assets\//i.test(html)) {
        throw new Error('studio-canvas dist/ui/index.html still references external ./assets/');
      }

      fs.writeFileSync(indexPath, html, 'utf8');
      for (const filePath of inlinedFiles) {
        fs.rmSync(filePath, { force: true });
      }
      const assetsDir = path.join(uiRoot, 'assets');
      if (fs.existsSync(assetsDir) && fs.readdirSync(assetsDir).length === 0) {
        fs.rmdirSync(assetsDir);
      }
    },
  };
}

export default defineConfig({
  plugins: [react(), emitPluginBundleAssets()],
  base: './',
  resolve: {
    alias: {
      '@nomi-ai/plugin-sdk/client': path.resolve(here, '../plugin-sdk/dist/client.js'),
      '@nomi-ai/plugin-sdk': path.resolve(here, '../plugin-sdk/dist/index.js'),
    },
  },
  build: {
    outDir: 'dist/ui',
    emptyOutDir: true,
    assetsInlineLimit: 0,
    rollupOptions: {
      input: path.join(here, 'index.html'),
    },
  },
});
