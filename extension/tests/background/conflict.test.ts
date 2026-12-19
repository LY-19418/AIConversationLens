import { describe, expect, it } from 'vitest';
import { planFailure, retryDelayMs } from '../../src/background/conflict';
import { BACKOFF_MAX_ATTEMPTS } from '../../src/shared/constants';
import { readCursor, rollbackCursorAdvance, writeCursor } from '../../src/shared/storage';

/**
 * E2-01：冲突分类。
 * 30011 = seq 顺序冲突（可重试 + 回滚本地计数）；
 * 30015 = 同一幂等键仍在处理（按 Retry-After 退避）；
 * 进入 paused_failed 前必须保留原 key / payload 与可恢复标记。
 */
describe('冲突分类（30011 / 30015）', () => {
  it('30011 标记可重试、不回滚成终态，并标记需要刷新本地游标', () => {
    const now = 1_700_000_000_000;
    const plan = planFailure({
      attempt: 0,
      errorCode: 30011,
      httpStatus: 409,
      now,
    });

    expect(plan.status).toBe('pending');
    expect(plan.action).toBe('retry-same-key');
    expect(plan.refreshCursor).toBe(true);
    expect(plan.recoverable).toBe(true);
    expect(plan.attempt).toBe(1);
    expect(plan.message).toContain('冲突');
    // 退避 2s 起，加 0~20% 抖动
    expect(plan.delayMs).toBeGreaterThanOrEqual(2000);
    expect(plan.delayMs).toBeLessThanOrEqual(2400);
    expect(plan.nextAttemptAt).toBe(now + plan.delayMs);
  });

  it('30015 按 Retry-After 退避，不被指数退避直接拉到 60s', () => {
    expect(retryDelayMs(30015, 1, 5000)).toBe(5000);
    expect(retryDelayMs(30015, 5, 5000)).toBe(5000);
    // 服务端未给头时按文档默认 2s 起算
    expect(retryDelayMs(30015, 3, null)).toBe(2000);

    const plan = planFailure({
      attempt: 2,
      errorCode: 30015,
      httpStatus: 429,
      retryAfterMs: 5000,
      now: 1_700_000_000_000,
    });
    expect(plan.status).toBe('pending');
    expect(plan.delayMs).toBe(5000);
    expect(plan.recoverable).toBe(true);
    expect(plan.refreshCursor).toBe(false);
  });

  it('重试次数用尽进入 paused_failed，但保留可恢复状态', () => {
    const plan = planFailure({
      attempt: BACKOFF_MAX_ATTEMPTS - 1,
      errorCode: 30011,
      httpStatus: 409,
    });

    expect(plan.status).toBe('paused_failed');
    expect(plan.recoverable).toBe(true);
    expect(plan.refreshCursor).toBe(true);
    expect(plan.delayMs).toBe(0);
  });

  it('30011 回滚本地已同步计数，保留 maxSeqNo 与去重键', async () => {
    await writeCursor('deepseek', 'conflict-conv', {
      maxSeqNo: 41,
      lastCount: 42,
      lastCollectedAt: '2026-12-15T09:30:00+08:00',
      seenKeys: ['pm:a', 'pm:b'],
    });

    const rolled = await rollbackCursorAdvance('deepseek', 'conflict-conv', 2);
    expect(rolled.lastCount).toBe(40);
    expect(rolled.maxSeqNo).toBe(41);
    expect(rolled.seenKeys).toEqual(['pm:a', 'pm:b']);
    expect(rolled.conflictCount).toBe(1);
    expect(rolled.lastConflictAt).toBeTruthy();

    const again = await rollbackCursorAdvance('deepseek', 'conflict-conv', 40);
    expect(again.lastCount).toBe(0);
    expect(again.conflictCount).toBe(2);

    const stored = await readCursor('deepseek', 'conflict-conv');
    expect(stored.lastCount).toBe(0);
  });
});
