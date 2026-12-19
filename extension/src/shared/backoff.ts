/**
 * 退避与错误分类（docs/09 §10、§18）。
 * 结论只在这里算，发送与队列只按结论执行，避免两处口径。
 */
import {
  BACKOFF_BASE_MS,
  BACKOFF_FACTOR,
  BACKOFF_MAX_MS,
  BACKOFF_MAX_ATTEMPTS,
} from './constants';

/** 2s → 4s → 8s → 16s → 32s → 60s → 60s → 60s，每步 +0~20% 抖动。 */
export function backoffDelay(
  attempt: number,
  retryAfterMs?: number | null,
  random: () => number = Math.random,
): number {
  const step = Math.min(
    BACKOFF_MAX_MS,
    BACKOFF_BASE_MS * Math.pow(BACKOFF_FACTOR, Math.max(0, attempt - 1)),
  );
  const jittered = Math.round(step * (1 + 0.2 * random()));
  if (retryAfterMs && retryAfterMs > 0) return Math.max(retryAfterMs, jittered);
  return jittered;
}

export type ErrorAction =
  | 'retry-same-key'
  | 'retry-new-key'
  | 'split-smaller'
  | 'pause-queue'
  | 'drop-batch'
  | 'fail-batch';

export interface ErrorDecision {
  action: ErrorAction;
  /** 面向用户的中文文案，不含 HTTP 状态码与内部字段名（docs/09 §14 文案原则） */
  message: string;
  /** 是否计入失败并停止自动重试 */
  terminal: boolean;
}

/** 服务端业务码或本地伪码（NETWORK / TIMEOUT / CONSENT_REQUIRED）。 */
export function classifyError(
  errorCode: number | string | null,
  httpStatus?: number | null,
): ErrorDecision {
  if (errorCode === 'NETWORK' || errorCode === 'TIMEOUT') {
    return { action: 'retry-same-key', message: '连不上本地服务，稍后自动重试。', terminal: false };
  }
  if (errorCode === 'CONSENT_REQUIRED') {
    return { action: 'pause-queue', message: '需要先同意采集规则才能同步。', terminal: false };
  }

  switch (errorCode) {
    case 20001:
    case 20002:
      return { action: 'pause-queue', message: '访问令牌不正确，请到设置里更新。', terminal: false };
    case 30015:
      return { action: 'retry-same-key', message: '上一次同步还在处理，稍等。', terminal: false };
    case 30011:
      return { action: 'retry-same-key', message: '同步冲突，正在重试。', terminal: false };
    case 50001:
    case 50002:
      return { action: 'retry-same-key', message: '本地服务异常，稍后自动重试。', terminal: false };
    case 50003:
      return { action: 'retry-same-key', message: '本地服务正在启动，稍后自动重试。', terminal: false };
    case 30009:
      return { action: 'retry-new-key', message: '数据包过大，正在重新分批。', terminal: false };
    case 10006:
      return { action: 'split-smaller', message: '数据包过大，正在重新分批。', terminal: false };
    case 30010:
      return { action: 'retry-new-key', message: '数据包校验异常，请重新采集。', terminal: true };
    case 30008:
      return { action: 'drop-batch', message: '该会话已不存在。', terminal: true };
    case 10003:
      return { action: 'fail-batch', message: '当前页面暂不支持采集。', terminal: true };
    case 10002:
      return { action: 'retry-new-key', message: '数据包无法解析，请重新采集。', terminal: true };
    case 10004:
      return { action: 'fail-batch', message: '有消息内容过长，未同步。', terminal: true };
    case 10001:
      return { action: 'fail-batch', message: '数据格式不正确，请重新采集。', terminal: true };
    default:
      break;
  }

  if (httpStatus != null && httpStatus >= 500) {
    return { action: 'retry-same-key', message: '本地服务异常，稍后自动重试。', terminal: false };
  }
  if (httpStatus === 401) {
    return { action: 'pause-queue', message: '访问令牌不正确，请到设置里更新。', terminal: false };
  }
  return { action: 'retry-same-key', message: '同步没有完成，稍后自动重试。', terminal: false };
}

export function shouldGiveUp(attempt: number): boolean {
  return attempt >= BACKOFF_MAX_ATTEMPTS;
}

/** Retry-After 头：秒或 HTTP 日期。 */
export function parseRetryAfterMs(headerValue: string | null): number | null {
  if (!headerValue) return null;
  const seconds = Number(headerValue);
  if (Number.isFinite(seconds)) return Math.max(0, Math.round(seconds * 1000));
  const date = Date.parse(headerValue);
  if (Number.isFinite(date)) return Math.max(0, date - Date.now());
  return null;
}
