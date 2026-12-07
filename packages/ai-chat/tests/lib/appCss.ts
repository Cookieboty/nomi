// 读 App.css 的用例共用入口。
//
// App.css 到 1200 行门禁上限（scripts/check-frontend-standards.mjs）后，会把自己
// 自成一体的形态拆成同目录下的分片（例如 App.chatFloat.css），再用顶部的
// `@import './App.chatFloat.css';` 引回来。用例断言的是「样式本身」，所以这里
// 顺着同目录的相对 @import 把分片拼回去，免得每拆一次样式就要改一圈断言。
import { existsSync, readFileSync } from 'node:fs';
import { dirname, resolve } from 'node:path';

/** 同目录相对 @import（只跟一层，够用且不会绕进循环） */
const LOCAL_IMPORT = /@import\s+['"]\.\/([^'"]+\.css)['"]\s*;/g;

/** 读一个样式入口文件，并把它的同目录相对 @import 分片按顺序接在后面 */
export function readCssWithImports(entry: string): string {
  const source = readFileSync(entry, 'utf8');
  const parts = [source];
  for (const [, name] of source.matchAll(LOCAL_IMPORT)) {
    const file = resolve(dirname(entry), name);
    if (existsSync(file)) parts.push(readFileSync(file, 'utf8'));
  }
  return parts.join('\n');
}
