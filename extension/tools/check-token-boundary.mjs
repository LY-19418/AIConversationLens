#!/usr/bin/env node
/**
 * Token 与出网边界检查（构建时执行）。
 *
 * MV3 没有对单个 storage 键的访问控制，所以边界靠「模块分层 + 构建期检查」保证：
 * 1. Content Script 与适配器不得 import tokenStore；
 * 2. 除 background/api.ts 外，任何扩展代码不得直接 fetch；
 * 3. Content Script 不得读写 localStorage / sessionStorage / Cookie。
 */
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, relative, sep } from 'node:path';
import { fileURLToPath } from 'node:url';

const ROOT = dirname(dirname(fileURLToPath(import.meta.url)));
const SRC = join(ROOT, 'src');

function walk(dir) {
  const out = [];
  for (const entry of readdirSync(dir)) {
    const full = join(dir, entry);
    if (statSync(full).isDirectory()) out.push(...walk(full));
    else if (/\.(ts|tsx)$/.test(entry)) out.push(full);
  }
  return out;
}

const files = walk(SRC);
const problems = [];

const TOKEN_RULES = [
  { test: /from\s+['"].*tokenStore['"]/, label: '引用 tokenStore' },
  { test: /\breadToken\b|\bwriteToken\b|\bhasToken\b/, label: '调用 Token API' },
  { test: /acl\.token/, label: '直接读写 Token 存储键' },
];

const STORAGE_RULES = [
  { test: /\b(?:window\.)?localStorage\s*[.[]/, label: '访问 localStorage' },
  { test: /\b(?:window\.)?sessionStorage\s*[.[]/, label: '访问 sessionStorage' },
  { test: /\bdocument\.cookie\b/, label: '访问 Cookie' },
];

const FETCH_RULE = { test: /(?<![.\w])fetch\s*\(/, label: '直接发起网络请求' };

for (const file of files) {
  const rel = relative(ROOT, file).split(sep).join('/');
  const source = readFileSync(file, 'utf8');
  const isContentSide = rel.startsWith('src/content/') || rel.startsWith('src/adapters/') || rel.startsWith('src/popup/');
  const isBackgroundApi = rel === 'src/background/api.ts';

  if (isContentSide) {
    for (const rule of TOKEN_RULES) {
      if (rule.test.test(source)) problems.push(`${rel}: ${rule.label}`);
    }
    for (const rule of STORAGE_RULES) {
      if (rule.test.test(source)) problems.push(`${rel}: ${rule.label}`);
    }
  }

  if (!isBackgroundApi) {
    if (FETCH_RULE.test.test(source)) problems.push(`${rel}: ${FETCH_RULE.label}（只有 src/background/api.ts 可以出网）`);
  }
}

if (problems.length > 0) {
  console.error('[token-boundary] 失败：');
  for (const problem of problems) console.error(`  - ${problem}`);
  process.exit(1);
}

console.log(`[token-boundary] 通过：检查了 ${files.length} 个文件，Token 与出网边界符合约定。`);
