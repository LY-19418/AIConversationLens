#!/usr/bin/env node
/**
 * E1-04 联调脚本：用 contracts/ 的 A-03 样例直接打真实后端（或假服务），
 * 验证鉴权、落库、幂等重放、同键异体四条线。
 *
 * 用法：
 *   node tools/e2e-sync.mjs --base http://127.0.0.1:8080 --token dev-token
 * 退出码 0 表示全部通过；非 0 会打印失败项。
 */
import { readFileSync } from 'node:fs';
import { randomUUID } from 'node:crypto';
import { dirname, join } from 'node:path';
import { fileURLToPath } from 'node:url';

const HERE = dirname(fileURLToPath(import.meta.url));
const CONTRACTS = join(HERE, '..', '..', 'contracts');

const args = process.argv.slice(2);
const getArg = (name, fallback) => {
  const index = args.indexOf(`--${name}`);
  return index >= 0 ? args[index + 1] : fallback;
};

const base = getArg('base', 'http://127.0.0.1:8080').replace(/\/+$/, '');
const token = getArg('token', 'dev-token');

const results = [];
function check(name, ok, detail) {
  results.push({ name, ok, detail });
  console.log(`${ok ? 'PASS' : 'FAIL'}  ${name}${detail ? `  ${detail}` : ''}`);
}

async function request(path, init = {}) {
  const response = await fetch(`${base}${path}`, init);
  const text = await response.text();
  let json = null;
  try {
    json = JSON.parse(text);
  } catch {
    json = null;
  }
  return { status: response.status, json, text };
}

const sample = JSON.parse(readFileSync(join(CONTRACTS, 'a03-sync.request.inserted.json'), 'utf8'));
const payload = {
  ...sample,
  conversation: {
    ...sample.conversation,
    platform_conversation_id: `e2e-${Date.now()}`,
    title: 'E1-04 联调样例（构造数据）',
  },
  messages: sample.messages.map((message, index) => ({
    ...message,
    platform_message_id: `e2e-msg-${Date.now()}-${index}`,
    dom_locator: {
      ...message.dom_locator,
      platform_message_id: `e2e-msg-${Date.now()}-${index}`,
    },
  })),
};

const bodyJson = JSON.stringify(payload);

// 1. 无 token → 401 / 20001
const noToken = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: { 'Content-Type': 'application/json', 'Idempotency-Key': randomUUID() },
  body: bodyJson,
});
check(
  '无 token 被拒绝',
  noToken.status === 401 && noToken.json?.code === 20001,
  `status=${noToken.status} code=${noToken.json?.code}`,
);

// 2. 首次同步 → inserted
const key = randomUUID();
const first = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
    'Idempotency-Key': key,
  },
  body: bodyJson,
});
const firstData = first.json?.data;
check(
  '首次同步成功',
  first.status === 200 && first.json?.code === 0 && Array.isArray(firstData?.results),
  `status=${first.status} inserted=${firstData?.batch?.inserted} unchanged=${firstData?.batch?.unchanged}`,
);
check(
  'seq_no 由服务端分配',
  typeof firstData?.cursor?.max_seq_no === 'number' && firstData.cursor.max_seq_no >= 0,
  `max_seq_no=${firstData?.cursor?.max_seq_no}`,
);

// 3. 同键同体 → 重放
const replay = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
    'Idempotency-Key': key,
  },
  body: bodyJson,
});
check(
  '同键同体重放',
  replay.status === 200 && replay.json?.data?.idempotent_replay === true,
  `idempotent_replay=${replay.json?.data?.idempotent_replay}`,
);

// 4. 同键异体 → 30010
const tamperedBody = JSON.stringify({
  ...payload,
  conversation: { ...payload.conversation, title: '被改过的标题' },
});
const conflict = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
    'Idempotency-Key': key,
  },
  body: tamperedBody,
});
check(
  '同键异体返回 30010',
  conflict.status === 409 && conflict.json?.code === 30010,
  `status=${conflict.status} code=${conflict.json?.code}`,
);

// 5. 换新 key 重发同内容 → unchanged
const again = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
    'Idempotency-Key': randomUUID(),
  },
  body: bodyJson,
});
check(
  '换 key 重发同内容 → 不重复落库',
  again.status === 200 && (again.json?.data?.batch?.inserted ?? 1) === 0,
  `inserted=${again.json?.data?.batch?.inserted} unchanged=${again.json?.data?.batch?.unchanged}`,
);

// 6. 501 条 → 30009
const tooMany = {
  ...payload,
  messages: Array.from({ length: 501 }, (_, index) => ({
    ...payload.messages[index % payload.messages.length],
    client_index: index,
  })),
};
const overflow = await request('/api/v1/conversations/sync', {
  method: 'POST',
  headers: {
    'Content-Type': 'application/json',
    Authorization: `Bearer ${token}`,
    'Idempotency-Key': randomUUID(),
  },
  body: JSON.stringify(tooMany),
});
check(
  '501 条返回 30009',
  overflow.status === 400 && overflow.json?.code === 30009,
  `status=${overflow.status} code=${overflow.json?.code}`,
);

const failed = results.filter((item) => !item.ok);
console.log(`\n${results.length - failed.length}/${results.length} 通过`);
if (failed.length > 0) {
  process.exitCode = 1;
}
