import { beforeAll, describe, expect, it } from 'vitest';
import { postSyncBatch } from '../../src/background/api';
import { CONSENT_VERSION, writeConsent, writeSettings } from '../../src/shared/storage';
import { resetTokenCache, writeToken } from '../../src/shared/tokenStore';
import { planBatches } from '../../src/shared/batch';
import type { SyncMessage } from '../../src/shared/types';

/**
 * E1-04 联调：真实 Go 后端（B1-03 已完成）。
 * 环境变量：AILENS_BASE_URL（默认 http://127.0.0.1:8080）、AILENS_TOKEN（默认 dev-token）。
 * 服务不可用时本文件标记 skip，不伪造通过。
 */
const BASE_URL = process.env.AILENS_BASE_URL ?? 'http://127.0.0.1:8080';
const TOKEN = process.env.AILENS_TOKEN ?? 'dev-token';

let backendAvailable = false;

function makeMessages(conversationId: string): SyncMessage[] {
  return [
    {
      client_index: 0,
      role: 'user',
      content: `E1-04 联调提问（构造数据）${conversationId}`,
      content_format: 'markdown',
      platform_message_id: `e2e-${conversationId}-0`,
      message_time: '2026-12-15T09:00:00+08:00',
      collected_at: '2026-12-15T09:30:00+08:00',
      is_incomplete: false,
      dom_locator: {
        schema_version: 1,
        platform: 'deepseek',
        adapter_version: 'ds-1.0.0',
        message_index: 0,
        platform_message_id: `e2e-${conversationId}-0`,
        text_hash: 'd'.repeat(40),
        collected_at: '2026-12-15T09:30:00+08:00',
      },
    },
    {
      client_index: 1,
      role: 'assistant',
      content: `E1-04 联调回答（构造数据）${conversationId}`,
      content_format: 'markdown',
      platform_message_id: `e2e-${conversationId}-1`,
      message_time: '2026-12-15T09:00:30+08:00',
      collected_at: '2026-12-15T09:30:00+08:00',
      is_incomplete: false,
      dom_locator: {
        schema_version: 1,
        platform: 'deepseek',
        adapter_version: 'ds-1.0.0',
        message_index: 1,
        platform_message_id: `e2e-${conversationId}-1`,
        text_hash: 'e'.repeat(40),
        collected_at: '2026-12-15T09:30:00+08:00',
      },
    },
  ];
}

function buildPayload(conversationId: string): string {
  const plan = planBatches(
    {
      platform: 'deepseek',
      platform_conversation_id: conversationId,
      title: 'E1-04 联调（构造数据）',
      url: `https://chat.deepseek.com/a/chat/s/${conversationId}`,
      is_deleted_on_platform: false,
    },
    makeMessages(conversationId),
    {
      clientVersion: '0.1.0',
      adapterVersion: 'ds-1.0.0',
      collectedAt: '2026-12-15T09:30:00+08:00',
      baseSeqNo: -1,
    },
  );
  return plan.batches[0].payloadJson;
}

beforeAll(async () => {
  await writeSettings({ serverUrl: BASE_URL });
  await writeConsent({ granted: true, version: CONSENT_VERSION, grantedAt: new Date().toISOString() });
  await writeToken(TOKEN);
  resetTokenCache();

  try {
    const response = await fetch(`${BASE_URL}/health`, { signal: AbortSignal.timeout(2000) });
    backendAvailable = response.ok;
  } catch {
    backendAvailable = false;
  }
  if (!backendAvailable) {
    console.warn(`[E1-04] 后端不可达（${BASE_URL}），真实联调用例跳过。`);
  }
});

describe('E1-04 真实后端联调', () => {
  it('首次同步落库 → 同键重放 → 换 key 不重复', async (ctx) => {
    if (!backendAvailable) ctx.skip();

    const conversationId = `e2e-conv-${Date.now()}`;
    const payload = buildPayload(conversationId);
    const key = crypto.randomUUID();

    const first = await postSyncBatch(payload, key);
    expect(first.ok).toBe(true);
    expect(first.data?.batch.inserted).toBe(2);
    expect(first.data?.conversation_created).toBe(true);
    expect(first.data?.cursor.max_seq_no).toBeGreaterThanOrEqual(1);

    const replay = await postSyncBatch(payload, key);
    expect(replay.ok).toBe(true);
    expect(replay.data?.idempotent_replay).toBe(true);
    expect(replay.data?.batch.inserted).toBe(2);

    const again = await postSyncBatch(payload, crypto.randomUUID());
    expect(again.ok).toBe(true);
    expect(again.data?.batch.inserted).toBe(0);
    expect(again.data?.batch.unchanged).toBe(2);
  });

  it('同键异体被服务端拒绝（30010）', async (ctx) => {
    if (!backendAvailable) ctx.skip();

    const conversationId = `e2e-conflict-${Date.now()}`;
    const payload = buildPayload(conversationId);
    const key = crypto.randomUUID();

    const first = await postSyncBatch(payload, key);
    expect(first.ok).toBe(true);

    const tampered = JSON.stringify({
      ...JSON.parse(payload),
      conversation: { ...JSON.parse(payload).conversation, title: '被改过的标题' },
    });
    const conflict = await postSyncBatch(tampered, key);
    expect(conflict.ok).toBe(false);
    expect(conflict.errorCode).toBe(30010);
  });
});
