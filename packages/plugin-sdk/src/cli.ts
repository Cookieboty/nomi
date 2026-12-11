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
    `<!doctype html>\n<html>\n<body>\n  <div id="app">Nomi Plugin Widget</div>\n  <script>\n    window.addEventListener('message', (e) => {\n      if (e.data && e.data.type === 'nomi:bridge-handshake' && e.data.init) {\n        document.getElementById('app').textContent = 'Loaded ' + e.data.init.pluginId + ' (' + e.data.init.locale + ')';\n      }\n    });\n  </script>\n</body>\n</html>\n`,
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

const ID_RE = /^[a-z0-9][a-z0-9._-]{1,63}$/;

const USAGE = [
  'Usage: nomi-plugin <init|validate|pack> <dir> [out.nomiplugin] [--id <plugin-id>]',
  '',
  '  init <dir> [--id <plugin-id>]   Create a starter plugin in <dir>.',
  '                                  Without --id, the plugin id is derived from the directory name',
  '                                  (falls back to studio.starter when it is not a valid id).',
  '  validate <dir>                  Check manifest.json and contributed files.',
  '  pack <dir> [out.nomiplugin]     Validate and pack <dir> into a .nomiplugin archive.',
  '',
].join('\n');

/** Split argv into positionals and the --id value (supports --id=x and --id x). */
export function parseCliArgs(argv: string[]): {
  positionals: string[];
  id?: string;
  idFlagSeen: boolean;
  unknownFlags: string[];
} {
  const positionals: string[] = [];
  const unknownFlags: string[] = [];
  let id: string | undefined;
  let idFlagSeen = false;
  for (let i = 0; i < argv.length; i++) {
    const arg = argv[i]!;
    if (arg === '--id') {
      idFlagSeen = true;
      const next = argv[i + 1];
      // Only consume the next token as the id when it looks like one; otherwise it is the <dir>.
      if (next !== undefined && ID_RE.test(next)) {
        id = next;
        i++;
      }
    } else if (arg.startsWith('--id=')) {
      idFlagSeen = true;
      id = arg.slice('--id='.length);
    } else if (arg === '--help' || arg === '-h') {
      positionals.unshift('help');
    } else if (arg.startsWith('--')) {
      unknownFlags.push(arg);
    } else {
      positionals.push(arg);
    }
  }
  return { positionals, id, idFlagSeen, unknownFlags };
}

/** Default plugin id for init: the directory name when it is a valid id, otherwise studio.starter. */
export function defaultPluginIdForDir(targetDir: string): string {
  const base = path.basename(path.resolve(targetDir)).toLowerCase();
  return ID_RE.test(base) ? base : 'studio.starter';
}

function runCli(argv: string[]): number {
  const { positionals, id, idFlagSeen, unknownFlags } = parseCliArgs(argv);
  const [cmd = 'help', dir = '.', third] = positionals;
  if (unknownFlags.length > 0) {
    process.stderr.write(`Unknown option: ${unknownFlags.join(', ')}\n${USAGE}`);
    return 1;
  }
  if (cmd === 'init') {
    if (idFlagSeen && (id === undefined || !ID_RE.test(id))) {
      process.stderr.write(
        id === undefined
          ? `Missing value for --id\n`
          : `Invalid --id "${id}": must match ${ID_RE}\n`,
      );
      return 1;
    }
    const pluginId = id ?? defaultPluginIdForDir(dir);
    const created = initPluginTemplate(dir, pluginId);
    process.stdout.write(`Initialized plugin template in ${created} (id=${pluginId})\n`);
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
  process.stdout.write(USAGE);
  return 0;
}

if (typeof process !== 'undefined' && process.argv[1]?.endsWith('cli.js')) {
  process.exitCode = runCli(process.argv.slice(2));
}
