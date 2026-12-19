import { afterAll, beforeAll, beforeEach, describe, expect, it } from 'vitest';
import { flushQueue, enqueueBatch } from '../../src/background/queue';
import { clearAllRecords, getRecord, putRecord } from '../../src/shared/idb';
import { planBatches } from '../../src/shared/batch';
import {
  CONSENT_VERSION,
  clearAllCursors,
  readCursor,
  writeConsent,
  writeQueuePause,
  writeCursor,
  writeSettings,
} from '../../src/shared/storage';
import { resetTokenCache, writeToken } from '../../src/shared/tokenStore';
import type { SyncMessage } from '../../src/shared/types';
import { installMemoryIndexedDb } from '../support/memory-indexeddb';

/**
 * E3-01：flushQueue 端到端。
 * 用内存 IndexedDB 桩 + 本地假服务，真正走「入队 → 取批 → 发送 → 写库」全链路，
 * 覆盖成功、30011 游标回滚重试、30015 Retry-After 退避、paused_failed 可恢复现场。
 */

type FakeServerModule = {
  createFakeServer: (options?: { token?: string }) => {
    listen: (port?: number) => Promise<number>;
    close: () => Promise<void>;
    injectFault: (
      platformConversationId: string,
      fault?: {
        status?: number;
        code?: number;
        message?: string;
        retryAfterSeconds?: number;
        times?: number;
      },
    ) => void;
  };
};

const TOKEN = 'queue-e2e-token';
let fake: Awaited<ReturnType<FakeServerModule['createFakeServer']>> | null = null;
let baseUrl = '';

function makeMessages(conversationId: string): SyncMessage[] {
  return [0, 1].map((index) => {
    const role: SyncMessage['role'] = index % 2 === 0 ? 'user' : 'assistant';
    return {
      client_index: index,
      role,
      content: `E3-01 队列联调（构造数据）${conversationId}-${index}`,
      content_format: 'markdown',
      platform_message_id: `e3-${conversationId}-${index}`,
      message_time: null,
      collected_at: '2026-12-17T09:30:00+08:00',
      is_incomplete: false,
      dom_locator: {
        schema_version: 1,
        platform: 'deepseek',
        adapter_version: 'ds-1.0.0',
        message_index: index,
        platform_message_id: `e3-${conversationId}-${index}`,
        text_hash: 'a'.repeat(40),
        collected_at: '2026-12-17T09:30:00+08:00',
      },
    };
  });
}

function buildPayload(conversationId: string): string {
  const plan = planBatches(
    {
      platform: 'deepseek',
      platform_conversation_id: conversationId,
      title: 'E3-01 队列联调（构造数据）',
      url: `https://chat.deepseek.com/a/chat/s/${conversationId}`,
      is_deleted_on_platform: false,
    },
    makeMessages(conversationId),
    {
      clientVersion: '0.1.0',
      adapterVersion: 'ds-1.0.0',
      collectedAt: '2026-12-17T09:30:00+08:00',
      baseSeqNo: -1,
    },
  );
  return plan.batches[0].payloadJson;
}

async function enqueue(conversationId: string, now: number): Promise<{ key: string; payload: string }> {
  const payload = buildPayload(conversationId);
  const record = await enqueueBatch({
    conversationKey: `deepseek:${conversationId}`,
    payloadJson: payload,
    messageCount: 2,
    bytes: payload.length,
    now,
  });
  return { key: record.idempotencyKey, payload };
}

beforeAll(async () => {
  installMemoryIndexedDb();
  const path = '../../tools/fake-sync-server.mjs';
  const module = (await import(/* @vite-ignore */ path)) as FakeServerModule;
  fake = module.createFakeServer({ token: TOKEN });
  const port = await fake.listen(0);
  baseUrl = `http://127.0.0.1:${port}`;

  await writeSettings({ serverUrl: baseUrl });
  await writeConsent({ granted: true, version: CONSENT_VERSION, grantedAt: new Date().toISOString() });
  await writeToken(TOKEN);
  resetTokenCache();
});

afterAll(async () => {
  await fake?.close();
});

beforeEach(async () => {
  await clearAllRecords();
  await clearAllCursors();
  await writeQueuePause({ paused: false, reason: null, at: null });
});

describe('flushQueue 端到端（内存 IndexedDB + 假服务）', () => {
  it('入队先落库 → 发送成功 → 标记 done 并推进游标', async () => {
    const now = Date.now();
    const conversationId = `queue-success-${now}`;
    const { key } = await enqueue(conversationId, now);

    const queued = await getRecord(key);
    expect(queued?.status).toBe('pending');
    expect(queued?.attempt).toBe(0);

    const summary = await flushQueue({ now });
    expect(summary).toMatchObject({
      attempted: 1,
      done: 1,
      pending: 0,
      failed: 0,
      pausedFailed: 0,
      inserted: 2,
    });

    const stored = await getRecord(key);
    expect(stored?.status).toBe('done');
    expect(stored?.lastErrorCode).toBeNull();

    const cursor = await readCursor('deepseek', conversationId);
    expect(cursor.maxSeqNo).toBe(1);
    expect(cursor.lastCount).toBe(0);
  });

  it('30011：回滚本地计数并保留原 key，重传成功后补回计数', async () => {
    const now = Date.now();
    const conversationId = `queue-30011-${now}`;
    await writeCursor('deepseek', conversationId, {
      maxSeqNo: 1,
      lastCount: 2,
      lastCollectedAt: null,
      seenKeys: ['pm:old-1', 'pm:old-2'],
    });
    fake?.injectFault(conversationId, {
      status: 409,
      code: 30011,
      message: '消息顺序冲突',
      retryAfterSeconds: undefined,
    });

    const { key, payload } = await enqueue(conversationId, now);

    const first = await flushQueue({ now });
    expect(first.done).toBe(0);
    expect(first.pending).toBe(1);
    expect(first.lastErrorCode).toBe(30011);

    const afterConflict = await getRecord(key);
    expect(afterConflict?.status).toBe('pending');
    expect(afterConflict?.attempt).toBe(1);
    expect(afterConflict?.lastErrorCode).toBe('30011');
    expect(afterConflict?.recoverable).toBe(true);
    expect(afterConflict?.cursorRolledBack).toBe(true);
    expect(afterConflict?.idempotencyKey).toBe(key);
    expect(afterConflict?.payloadJson).toBe(payload);

    const rolledCursor = await readCursor('deepseek', conversationId);
    expect(rolledCursor.lastCount).toBe(0);
    expect(rolledCursor.maxSeqNo).toBe(1);
    expect(rolledCursor.conflictCount).toBe(1);
    expect(rolledCursor.lastConflictAt).toBeTruthy();
    expect(rolledCursor.seenKeys).toEqual(['pm:old-1', 'pm:old-2']);

    const second = await flushQueue({ now: now + 10_000 });
    expect(second.done).toBe(1);

    const afterRetry = await getRecord(key);
    expect(afterRetry?.status).toBe('done');

    const restored = await readCursor('deepseek', conversationId);
    expect(restored.lastCount).toBe(2);
    expect(restored.maxSeqNo).toBe(1);
  });

  it('30015：按 Retry-After 退避，未到时间不发送', async () => {
    const now = Date.now();
    const conversationId = `queue-30015-${now}`;
    fake?.injectFault(conversationId, {
      status: 429,
      code: 30015,
      message: '上一次同步还在处理中',
      retryAfterSeconds: 3,
    });

    const { key } = await enqueue(conversationId, now);

    const first = await flushQueue({ now });
    expect(first.done).toBe(0);
    expect(first.pending).toBe(1);
    expect(first.lastErrorCode).toBe(30015);

    const waiting = await getRecord(key);
    expect(waiting?.status).toBe('pending');
    expect(waiting?.lastRetryAfterMs).toBe(3000);
    expect(waiting?.nextAttemptAt).toBe(now + 3000);

    const notDue = await flushQueue({ now: now + 2999 });
    expect(notDue.attempted).toBe(0);
    expect((await getRecord(key))?.status).toBe('pending');

    const due = await flushQueue({ now: now + 3001 });
    expect(due.done).toBe(1);
    expect((await getRecord(key))?.status).toBe('done');
  });

  it('尝试用尽进入 paused_failed，保留 key、payload、attempt 与可恢复标记', async () => {
    const now = Date.now();
    const conversationId = `queue-paused-${now}`;
    fake?.injectFault(conversationId, {
      status: 500,
      code: 50001,
      message: '本地服务异常',
    });

    const { key, payload } = await enqueue(conversationId, now);
    const queued = await getRecord(key);
    expect(queued).toBeTruthy();
    await putRecord({ ...queued!, attempt: 7 });

    const summary = await flushQueue({ now });
    expect(summary.pausedFailed).toBe(1);
    expect(summary.done).toBe(0);

    const paused = await getRecord(key);
    expect(paused?.status).toBe('paused_failed');
    expect(paused?.attempt).toBe(8);
    expect(paused?.recoverable).toBe(true);
    expect(typeof paused?.pausedAt).toBe('number');
    expect(paused?.idempotencyKey).toBe(key);
    expect(paused?.payloadJson).toBe(payload);

    const retried = await flushQueue({ retryPausedFailed: true, now: now + 60_000 });
    expect(retried.done).toBe(1);
    expect((await getRecord(key))?.status).toBe('done');
  });
});
