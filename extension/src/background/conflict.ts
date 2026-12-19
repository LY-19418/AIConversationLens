/**
 * 冲突分类（docs/09 §10、§14）。
 *
 * 只做纯计算：给定一批的尝试次数与服务端错误码，算出下一状态、退避时间，
 * 以及是否要在进入 paused_failed 前保留可恢复现场（原 key、原 payload、游标回滚标记）。
 * 发送与写库仍由 queue.ts 执行，这样分类可以单独测试。
 */
import { BACKOFF_BASE_MS } from '../shared/constants';
import { backoffDelay, classifyError, shouldGiveUp, type ErrorDecision } from '../shared/backoff';

export interface FailureInput {
  /** 该批已尝试次数（不含本次） */
  attempt: number;
  errorCode: number | string | null;
  httpStatus?: number | null;
  /** 服务端 Retry-After 换算成的毫秒 */
  retryAfterMs?: number | null;
  now?: number;
}

export interface FailurePlan {
  action: ErrorDecision['action'];
  status: 'pending' | 'paused_failed' | 'failed';
  attempt: number;
  /** pending 时是下次可发送时刻；其余状态等于 now */
  nextAttemptAt: number;
  delayMs: number;
  /** 是否保留原 key 与 payload，允许用户或下次采集再试 */
  recoverable: boolean;
  /** 30011：服务端整批回滚，需要先回滚本地计数再重传 */
  refreshCursor: boolean;
  errorCode: string;
  message: string;
}

/**
 * 30015 按 Retry-After 退避：有头就取 max(Retry-After, 2s)，没有头按 2s 起算，
 * 不跟随指数退避直接跳到 60s（docs/09 §10.2 特例）。
 */
export function retryDelayMs(
  errorCode: number | string | null,
  attempt: number,
  retryAfterMs?: number | null,
): number {
  if (errorCode === 30015) {
    if (retryAfterMs != null && retryAfterMs > 0) {
      return Math.max(retryAfterMs, BACKOFF_BASE_MS);
    }
    return BACKOFF_BASE_MS;
  }
  return backoffDelay(attempt, retryAfterMs ?? null);
}

export function planFailure(input: FailureInput): FailurePlan {
  const now = input.now ?? Date.now();
  const decision = classifyError(input.errorCode ?? null, input.httpStatus ?? null);
  const attempt = input.attempt + 1;
  const errorCode = String(input.errorCode ?? 'UNKNOWN');
  const base = {
    action: decision.action,
    attempt,
    errorCode,
    message: decision.message,
  };

  if (decision.action === 'retry-same-key' || decision.action === 'retry-new-key') {
    // 30011 无论是否放弃自动重试，都要先回滚本地计数（服务端已整批回滚）
    const refreshCursor = input.errorCode === 30011;
    if (shouldGiveUp(attempt) || decision.terminal) {
      return {
        ...base,
        status: 'paused_failed',
        nextAttemptAt: now,
        delayMs: 0,
        recoverable: true,
        refreshCursor,
      };
    }

    const delayMs = retryDelayMs(input.errorCode, attempt, input.retryAfterMs ?? null);
    return {
      ...base,
      status: 'pending',
      nextAttemptAt: now + delayMs,
      delayMs,
      recoverable: true,
      refreshCursor,
    };
  }

  if (decision.action === 'pause-queue') {
    return {
      ...base,
      status: 'pending',
      nextAttemptAt: now,
      delayMs: 0,
      recoverable: true,
      refreshCursor: false,
    };
  }

  return {
    ...base,
    status: 'failed',
    nextAttemptAt: now,
    delayMs: 0,
    recoverable: false,
    refreshCursor: false,
  };
}
