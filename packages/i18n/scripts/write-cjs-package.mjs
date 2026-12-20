import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), '..');
function isEntrypoint() {
  if (!process.argv[1]) return false;
  try {
    return fs.realpathSync(process.argv[1]) === fs.realpathSync(fileURLToPath(import.meta.url));
  } catch {
    return path.resolve(process.argv[1]) === fileURLToPath(import.meta.url);
  }
}

export function writeCjsPackage(targetCjsDir = path.join(root, 'dist-cjs')) {
  fs.mkdirSync(targetCjsDir, { recursive: true });
  fs.writeFileSync(path.join(targetCjsDir, 'package.json'), '{\n  "type": "commonjs"\n}\n');
}

if (isEntrypoint()) {
  writeCjsPackage();
}
