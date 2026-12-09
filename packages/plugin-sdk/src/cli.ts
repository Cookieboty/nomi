#!/usr/bin/env node
import crypto from 'node:crypto';
import fs from 'node:fs';
import path from 'node:path';

import type { PluginManifest } from './types';
import { validatePluginDir } from './validate';
import { buildZipBuffer, collectDirectoryEntries } from './zip';

export function initPluginTemplate(targetDir: string, pluginId = 'studio.starter'): string {
  const abs = path.resolve(targetDir);
  fs.mkdirSync(path.join(abs, 'styles'), { recursive: true });
  fs.mkdirSync(path.join(abs, 'slots'), { recursive: true });

  const manifest: PluginManifest = {
    schemaVersion: 1,
    id: pluginId,
    version: '0.1.0',
    name: { en: 'Starter Workbench Plugin', zh: '工作台入门插件' },
    description: {
      en: 'Adds custom styling tokens and a sandboxed widget slot.',
      zh: '提供自定义工作台样式与沙箱微件槽位。',
    },
    permissions: ['ui:css', 'ui:slots'],
    contributes: {
      styles: ['styles/theme.css'],
      uiSlots: [
        {
          slot: 'workbench.widget',
          id: 'status-widget',
          title: 'Status Widget',
          entry: 'slots/widget.html',
        },
      ],
    },
  };

  fs.writeFileSync(path.join(abs, 'manifest.json'), JSON.stringify(manifest, null, 2) + '\n');
  fs.writeFileSync(
    path.join(abs, 'styles', 'theme.css'),
    `[data-nomi-part="workbench"] {\n  --wb-plugin-accent: var(--cd-color-accent);\n}\n`,
  );
  fs.writeFileSync(
    path.join(abs, 'slots', 'widget.html'),
    `<!doctype html>\n<html>\n<body>\n  <div id="app">Nomi Plugin Widget</div>\n  <script>\n    window.addEventListener('message', (e) => {\n      if (e.data && e.data.type === 'nomi:plugin-init') {\n        document.getElementById('app').textContent = 'Loaded ' + e.data.pluginId + ' (' + e.data.locale + ')';\n      }\n    });\n  </script>\n</body>\n</html>\n`,
  );
  return abs;
}

export function packPluginDir(
  sourceDir: string,
  outFile?: string,
): { outPath: string; sha256: string; bytes: number } {
  const report = validatePluginDir(sourceDir);
  if (!report.valid || !report.manifest) {
    const msgs = report.issues.map((i) => `${i.level}: ${i.message}`).join('; ');
    throw new Error(`Plugin validation failed: ${msgs}`);
  }
  const dest = path.resolve(
    outFile ?? path.join(sourceDir, `${report.manifest.id}-${report.manifest.version}.nomiplugin`),
  );
  const zip = buildZipBuffer(collectDirectoryEntries(sourceDir));
  fs.writeFileSync(dest, zip);
  const sha256 = crypto.createHash('sha256').update(zip).digest('hex');
  return { outPath: dest, sha256, bytes: zip.length };
}

function runCli(argv: string[]): number {
  const [cmd = 'help', dir = '.', third] = argv;
  if (cmd === 'init') {
    const idFlagIdx = argv.indexOf('--id');
    const pluginId =
      idFlagIdx >= 0 && argv[idFlagIdx + 1] ? argv[idFlagIdx + 1]! : 'studio.starter';
    const created = initPluginTemplate(dir, pluginId);
    process.stdout.write(`Initialized plugin template in ${created}\n`);
    return 0;
  }
  if (cmd === 'validate') {
    const report = validatePluginDir(path.resolve(dir));
    process.stdout.write(`Valid: ${report.valid} (tier=${report.tier})\n`);
    for (const issue of report.issues) {
      process.stdout.write(`- [${issue.level}] ${issue.message}\n`);
    }
    return report.valid ? 0 : 1;
  }
  if (cmd === 'pack') {
    const res = packPluginDir(path.resolve(dir), third);
    process.stdout.write(`Packed ${res.outPath} (${res.bytes} bytes, sha256=${res.sha256})\n`);
    return 0;
  }
  process.stdout.write('Usage: nomi-plugin <init|validate|pack> <dir> [out.nomiplugin]\n');
  return 0;
}

if (typeof process !== 'undefined' && process.argv[1]?.endsWith('cli.js')) {
  process.exitCode = runCli(process.argv.slice(2));
}
