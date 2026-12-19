import { describe, expect, it } from 'vitest';
import {
  backoffDelay,
  classifyError,
  parseRetryAfterMs,
  shouldGiveUp,
} from '../../src/shared/backoff';

describe('退避与错误分类', () => {
  it('无 Retry-After 时是 2s→4s→8s→16s→32s→60s→60s→60s（抖动 0）', () => {
    const sequence = Array.from({ length: 8 }, (_, index) => backoffDelay(index + 1, null, () => 0));
    expect(sequence).toEqual([2000, 4000, 8000, 16000, 32000, 60000, 60000, 60000]);
  });

  it('抖动最多 +20%', () => {
    expect(backoffDelay(1, null, () => 1)).toBe(2400);
    expect(backoffDelay(1, null, () => 0.5)).toBe(2200);
  });

  it('Retry-After 取较大值', () => {
    expect(backoffDelay(1, 5000, () => 0)).toBe(5000);
    expect(backoffDelay(3, 2000, () => 0)).toBe(8000);
  });

  it('8 次后放弃', () => {
    expect(shouldGiveUp(7)).toBe(false);
    expect(shouldGiveUp(8)).toBe(true);
  });

  it('鉴权错误暂停队列且不重试', () => {
    expect(classifyError(20002).action).toBe('pause-queue');
    expect(classifyError(20001).action).toBe('pause-queue');
  });

  it('可重试的码沿用旧 key', () => {
    for (const code of [30011, 30015, 50001, 50002, 50003, 'NETWORK', 'TIMEOUT']) {
      expect(classifyError(code).action).toBe('retry-same-key');
    }
  });

  it('同键异体与内容错误不再自动重试', () => {
    expect(classifyError(30010).terminal).toBe(true);
    expect(classifyError(10004).action).toBe('fail-batch');
    expect(classifyError(10003).terminal).toBe(true);
    expect(classifyError(30008).action).toBe('drop-batch');
  });

  it('文案不含状态码或内部字段名', () => {
    for (const code of [20002, 30011, 30015, 50003, 10006, 30010, 'NETWORK']) {
      const { message } = classifyError(code);
      expect(message).not.toMatch(/\d{5}|HTTP|status|code|sql|gorm/i);
    }
  });

  it('解析 Retry-After', () => {
    expect(parseRetryAfterMs('2')).toBe(2000);
    expect(parseRetryAfterMs(null)).toBeNull();
    expect(parseRetryAfterMs('not-a-number')).toBeNull();
  });
});
