/**
 * 同步队列（docs/09 §11）。
 * 入队先落 IndexedDB，再尝试发送；内存状态不作为真相。
 * 同一会话串行、不同会话可并行；SW 回收后 inflight 沿用原 key 重发。
 */
import { MAX_PENDING_BATCHES_PER_CONVERSATION } from '../shared/constants';
import {
  deleteRecord,
  getAllRecords,
  putRecord,
  summarize,
  type QueueRecord,
} from '../shared/idb';
import {
  readCursor,
  readQueuePause,
  rollbackCursorAdvance,
  writeCursor,
  writeQueuePause,
} from '../shared/storage';
import type { PlatformCode, SyncResponseData } from '../shared/types';
import { postSyncBatch } from './api';
import { planFailure } from './conflict';
import { scheduleQueueWake } from './alarms';

export interface FlushSummary {
  attempted: number;
  done: number;
  pending: number;
  failed: number;
  pausedFailed: number;
  inserted: number;
  updated: number;
  unchanged: number;
  rejected: number;
  paused: boolean;
  pausedReason: string | null;
  lastErrorCode: number | string | null;
  lastMessage: string;
}

export interface FlushOptions {
  /** Popup 里点「重试」时把 paused_failed 也拉起来 */
  retryPausedFailed?: boolean;
  now?: number;
}

export function newIdempotencyKey(): string {
  const cryptoApi = globalThis.crypto;
  if (cryptoApi && typeof cryptoApi.randomUUID === 'function') return cryptoApi.randomUUID();
  // 兜底：非安全上下文少见，但仍要满足 ≤64 字符且唯一
  const random = Math.random().toString(16).slice(2);
  return `k-${Date.now().toString(16)}-${random}`.slice(0, 64);
}

export function conversationKeyOf(platform: PlatformCode, platformConversationId: string): string {
  return `${platform}:${platformConversationId}`;
}

function splitConversationKey(key: string): { platform: PlatformCode; conversationId: string } {
  const index = key.indexOf(':');
  if (index < 0) return { platform: 'deepseek', conversationId: key };
  return {
    platform: key.slice(0, index) as PlatformCode,
    conversationId: key.slice(index + 1),
  };
}

export async function countOutstanding(conversationKey: string): Promise<number> {
  const records = await getAllRecords();
  return records.filter(
    (record) =>
      record.conversationKey === conversationKey &&
      (record.status === 'pending' || record.status === 'inflight'),
  ).length;
}

export async function enqueueBatch(params: {
  conversationKey: string;
  payloadJson: string;
  messageCount: number;
  bytes: number;
  now?: number;
}): Promise<QueueRecord> {
  const now = params.now ?? Date.now();
  const outstanding = await countOutstanding(params.conversationKey);
  if (outstanding >= MAX_PENDING_BATCHES_PER_CONVERSATION) {
    throw new Error('QUEUE_FULL');
  }

  const record: QueueRecord = {
    idempotencyKey: newIdempotencyKey(),
    conversationKey: params.conversationKey,
    payloadJson: params.payloadJson,
    status: 'pending',
    attempt: 0,
    nextAttemptAt: now,
    lastErrorCode: null,
    createdAt: now,
    updatedAt: now,
    messageCount: params.messageCount,
    bytes: params.bytes,
  };
  await putRecord(record);
  return record;
}

async function applySuccess(record: QueueRecord, data: SyncResponseData): Promise<void> {
  const { platform, conversationId } = splitConversationKey(record.conversationKey);
  const cursor = await readCursor(platform, conversationId);
  await writeCursor(platform, conversationId, {
    ...cursor,
    // 30011 回滚过的批次重传成功后，把当时回滚的条数补回本地计数
    lastCount: record.cursorRolledBack ? cursor.lastCount + record.messageCount : cursor.lastCount,
    maxSeqNo: Math.max(cursor.maxSeqNo, data.cursor.max_seq_no),
    lastCollectedAt: new Date().toISOString(),
  });
}

let flushing = false;

export async function flushQueue(options: FlushOptions = {}): Promise<FlushSummary> {
  const now = options.now ?? Date.now();
  const summary: FlushSummary = {
    attempted: 0,
    done: 0,
    pending: 0,
    failed: 0,
    pausedFailed: 0,
    inserted: 0,
    updated: 0,
    unchanged: 0,
    rejected: 0,
    paused: false,
    pausedReason: null,
    lastErrorCode: null,
    lastMessage: '',
  };

  if (flushing) return summary;
  flushing = true;

  try {
    const pauseState = await readQueuePause();
    if (pauseState.paused) {
      const all = await getAllRecords();
      const counts = summarize(all);
      return {
        ...summary,
        pending: counts.pending + counts.inflight,
        failed: counts.failed,
        pausedFailed: counts.pausedFailed,
        paused: true,
        pausedReason: pauseState.reason,
        lastMessage: pauseState.reason ?? '同步已暂停。',
      };
    }

    const all = await getAllRecords();
    const eligible = all.filter((record) => {
      if (record.status === 'paused_failed') return options.retryPausedFailed === true;
      if (record.status !== 'pending' && record.status !== 'inflight') return false;
      return record.nextAttemptAt <= now;
    });

    const groups = new Map<string, QueueRecord[]>();
    for (const record of eligible) {
      const list = groups.get(record.conversationKey) ?? [];
      list.push(record);
      groups.set(record.conversationKey, list);
    }

    const runGroup = async (records: QueueRecord[]): Promise<void> => {
      const ordered = [...records].sort((a, b) => a.createdAt - b.createdAt);
      for (const record of ordered) {
        summary.attempted += 1;
        const inflight: QueueRecord = { ...record, status: 'inflight', updatedAt: Date.now() };
        await putRecord(inflight);

        const result = await postSyncBatch(record.payloadJson, record.idempotencyKey);

        if (result.ok && result.data) {
          summary.done += 1;
          summary.inserted += result.data.batch.inserted;
          summary.updated += result.data.batch.updated;
          summary.unchanged += result.data.batch.unchanged;
          summary.rejected += result.data.batch.rejected;
          await applySuccess(record, result.data);
          await putRecord({ ...inflight, status: 'done', updatedAt: Date.now(), lastErrorCode: null });
          continue;
        }

        const plan = planFailure({
          attempt: record.attempt,
          errorCode: result.errorCode ?? null,
          httpStatus: result.status,
          retryAfterMs: result.retryAfterMs ?? null,
          now,
        });
        summary.lastErrorCode = result.errorCode ?? null;
        summary.lastMessage = plan.message;

        if (plan.action === 'pause-queue') {
          await putRecord({
            ...inflight,
            status: 'pending',
            lastErrorCode: plan.errorCode,
            recoverable: true,
            updatedAt: Date.now(),
          });
          await writeQueuePause({
            paused: true,
            reason: plan.message,
            at: new Date().toISOString(),
          });
          summary.paused = true;
          summary.pausedReason = plan.message;
          scheduleQueueWake(60000);
          return;
        }

        if (plan.action === 'retry-same-key' || plan.action === 'retry-new-key') {
          // 30011：服务端整批回滚，先回滚本地计数，避免上滚守卫按虚高计数误拦
          let rolledBack = record.cursorRolledBack === true;
          if (plan.refreshCursor && !rolledBack) {
            const { platform, conversationId } = splitConversationKey(record.conversationKey);
            try {
              await rollbackCursorAdvance(platform, conversationId, record.messageCount);
              rolledBack = true;
            } catch {
              // 游标回滚失败不阻断重试：下次采集会按服务端 dedupe_key 再判
            }
          }

          if (plan.status === 'paused_failed') {
            summary.pausedFailed += 1;
            await putRecord({
              ...inflight,
              status: 'paused_failed',
              attempt: plan.attempt,
              lastErrorCode: plan.errorCode,
              recoverable: true,
              pausedAt: Date.now(),
              lastRetryAfterMs: null,
              cursorRolledBack: rolledBack,
              updatedAt: Date.now(),
            });
            continue;
          }

          summary.pending += 1;
          await putRecord({
            ...inflight,
            status: 'pending',
            attempt: plan.attempt,
            nextAttemptAt: plan.nextAttemptAt,
            lastErrorCode: plan.errorCode,
            recoverable: plan.recoverable,
            lastRetryAfterMs: plan.delayMs,
            cursorRolledBack: rolledBack,
            updatedAt: Date.now(),
          });
          scheduleQueueWake(plan.delayMs);
          continue;
        }

        // drop-batch / fail-batch / split-smaller：不再自动重试
        summary.failed += 1;
        await putRecord({
          ...inflight,
          status: 'failed',
          attempt: plan.attempt,
          lastErrorCode: plan.errorCode,
          recoverable: false,
          updatedAt: Date.now(),
        });
      }
    };

    await Promise.all(Array.from(groups.values()).map(runGroup));

    if (summary.done > 0 && summary.pending === 0 && summary.pausedFailed === 0) {
      // 队列清空后顺手清掉 24h 前的 done 记录
      const refreshed = await getAllRecords();
      const stale = refreshed.filter(
        (record) => record.status === 'done' && Date.now() - record.updatedAt > 24 * 60 * 60 * 1000,
      );
      for (const record of stale) await deleteRecord(record.idempotencyKey);
    }

    return summary;
  } finally {
    flushing = false;
  }
}

export async function queueSnapshot(): Promise<{
  pending: number;
  inflight: number;
  failed: number;
  pausedFailed: number;
  done: number;
  paused: boolean;
  pausedReason: string | null;
}> {
  const records = await getAllRecords();
  const counts = summarize(records);
  const pauseState = await readQueuePause();
  return { ...counts, paused: pauseState.paused, pausedReason: pauseState.reason };
}
