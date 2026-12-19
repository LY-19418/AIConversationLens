/**
 * 唯一出网点（docs/03 3.3、docs/09 §2）。
 *
 * 只有本文件允许 `fetch` 后端；Content Script 与适配器不得 import 本文件。
 * 每次请求前先过两道闸：
 *  1. 隐私告知已同意（未同意 → 直接返回 CONSENT_REQUIRED，**一个字节都不发**）；
 *  2. 已有 Token（没有 → 20001，同样不发）。
 * 请求头固定 `Authorization: Bearer`，同步再加 `Idempotency-Key`。
 */
import { AUTH_PROBE_PATH, HEALTH_PATH, SYNC_PATH } from '../shared/constants';
import { parseRetryAfterMs } from '../shared/backoff';
import { isConsentGranted, readSettings } from '../shared/storage';
import { readToken } from '../shared/tokenStore';
import type { ApiEnvelope, SyncResponseData } from '../shared/types';

const REQUEST_TIMEOUT_MS = 15000;

export interface CallContext {
  serverUrl: string;
  token: string;
}

export interface SyncCallResult {
  ok: boolean;
  status: number;
  data?: SyncResponseData;
  errorCode?: number | string;
  message: string;
  retryAfterMs?: number | null;
  requestId?: string;
}

export interface HealthResult {
  ok: boolean;
  message: string;
  requestId?: string;
}

/** 测试注入用；生产走全局 fetch。 */
let fetchImpl: typeof fetch = (...args) => fetch(...args);

export function setFetchImpl(impl: typeof fetch): void {
  fetchImpl = impl;
}

export function resetFetchImpl(): void {
  fetchImpl = (...args) => fetch(...args);
}

export function joinUrl(serverUrl: string, path: string): string {
  return `${serverUrl.replace(/\/+$/, '')}${path}`;
}

/** 读取并校验出网所需配置。不满足时返回结构化原因，不抛异常。 */
export async function resolveCallContext(): Promise<
  { ok: true; context: CallContext } | { ok: false; errorCode: number | string; message: string }
> {
  if (!(await isConsentGranted())) {
    return { ok: false, errorCode: 'CONSENT_REQUIRED', message: '需要先同意采集规则才能同步。' };
  }

  const settings = await readSettings();
  if (!/^https?:\/\//i.test(settings.serverUrl)) {
    return { ok: false, errorCode: 'CONFIG', message: '服务地址不正确，请到设置里检查。' };
  }

  const token = await readToken();
  if (!token) {
    return { ok: false, errorCode: 20001, message: '缺少访问令牌，请到设置里填写。' };
  }

  return { ok: true, context: { serverUrl: settings.serverUrl, token } };
}

interface RawHttpResult {
  status: number;
  bodyText: string;
  retryAfterMs: number | null;
  networkError?: 'NETWORK' | 'TIMEOUT';
}

async function httpJson(
  url: string,
  init: RequestInit,
  timeoutMs = REQUEST_TIMEOUT_MS,
): Promise<RawHttpResult> {
  const controller = new AbortController();
  const timer = setTimeout(() => controller.abort(), timeoutMs);
  try {
    const response = await fetchImpl(url, { ...init, signal: controller.signal });
    const bodyText = await response.text();
    // Retry-After 既可能是秒数，也可能是 HTTP 日期（docs/09 §10.2）
    const retryAfterMs = parseRetryAfterMs(response.headers.get('Retry-After'));
    return { status: response.status, bodyText, retryAfterMs };
  } catch (error) {
    const aborted = error instanceof Error && error.name === 'AbortError';
    return {
      status: 0,
      bodyText: '',
      retryAfterMs: null,
      networkError: aborted ? 'TIMEOUT' : 'NETWORK',
    };
  } finally {
    clearTimeout(timer);
  }
}

function parseEnvelope<T>(bodyText: string): ApiEnvelope<T> | null {
  try {
    const parsed = JSON.parse(bodyText) as ApiEnvelope<T>;
    if (typeof parsed !== 'object' || parsed === null) return null;
    return parsed;
  } catch {
    return null;
  }
}

/**
 * 鉴权探针：只读一次 /api/v1 接口，用真实 401 区分「服务在跑」和「令牌对」。
 * `/health` 不过 Auth 中间件，所以不能用它判断令牌。
 */
export async function probeAuth(context?: CallContext): Promise<HealthResult> {
  const resolved = context ? { ok: true as const, context } : await resolveCallContext();
  if (!resolved.ok) return { ok: false, message: resolved.message };

  const result = await httpJson(
    joinUrl(resolved.context.serverUrl, AUTH_PROBE_PATH),
    {
      method: 'GET',
      headers: { Authorization: `Bearer ${resolved.context.token}` },
    },
    5000,
  );

  if (result.networkError) {
    return { ok: false, message: '连不上本地服务，请确认服务已启动。' };
  }
  if (result.status === 200) {
    return { ok: true, message: '已连接，访问令牌有效。', requestId: parseEnvelope(result.bodyText)?.request_id };
  }
  if (result.status === 401) {
    return { ok: false, message: '访问令牌不正确，请在设置里重新填写。' };
  }
  if (result.status === 503) {
    return { ok: false, message: '本地服务正在启动，稍后再试。' };
  }
  return { ok: false, message: '服务地址不可用，请检查设置。' };
}

/** A-01 健康检查；只读，不含对话内容。健康检查通过后再验一次令牌。 */
export async function checkHealth(context?: CallContext): Promise<HealthResult> {
  const resolved = context ? { ok: true as const, context } : await resolveCallContext();
  if (!resolved.ok) return { ok: false, message: resolved.message };

  const result = await httpJson(
    joinUrl(resolved.context.serverUrl, HEALTH_PATH),
    {
      method: 'GET',
      headers: { Authorization: `Bearer ${resolved.context.token}` },
    },
    5000,
  );

  if (result.networkError) {
    return { ok: false, message: '连不上本地服务，请确认服务已启动。' };
  }

  const envelope = parseEnvelope<{ status?: string }>(result.bodyText);
  if (result.status === 200 && envelope?.code === 0) {
    // /health 不校验令牌，必须再用一次受保护接口确认令牌，否则会误报「已连接」
    const auth = await probeAuth(resolved.context);
    return { ...auth, requestId: envelope.request_id };
  }
  if (result.status === 401) {
    return { ok: false, message: '访问令牌不正确，请检查设置。' };
  }
  if (result.status === 503) {
    return { ok: false, message: '本地服务正在启动，稍后再试。' };
  }
  return { ok: false, message: '服务地址不可用，请检查设置。' };
}

/**
 * A-03 同步一批。payloadJson 必须是入队时保存的原串（重试字节一致，docs/09 §7）。
 */
export async function postSyncBatch(
  payloadJson: string,
  idempotencyKey: string,
  context?: CallContext,
): Promise<SyncCallResult> {
  const resolved = context ? { ok: true as const, context } : await resolveCallContext();
  if (!resolved.ok) {
    return {
      ok: false,
      status: 0,
      errorCode: resolved.errorCode,
      message: resolved.message,
    };
  }

  const result = await httpJson(joinUrl(resolved.context.serverUrl, SYNC_PATH), {
    method: 'POST',
    headers: {
      Authorization: `Bearer ${resolved.context.token}`,
      'Content-Type': 'application/json',
      'Idempotency-Key': idempotencyKey,
    },
    body: payloadJson,
  });

  if (result.networkError) {
    return {
      ok: false,
      status: 0,
      errorCode: result.networkError,
      message:
        result.networkError === 'TIMEOUT'
          ? '连不上本地服务（请求超时），稍后自动重试。'
          : '连不上本地服务，稍后自动重试。',
    };
  }

  const envelope = parseEnvelope<SyncResponseData>(result.bodyText);

  if (result.status >= 200 && result.status < 300 && envelope?.code === 0 && envelope.data) {
    return {
      ok: true,
      status: result.status,
      data: envelope.data,
      message: 'ok',
      requestId: envelope.request_id,
    };
  }

  return {
    ok: false,
    status: result.status,
    errorCode: envelope?.code ?? result.status,
    message: envelope?.message ?? '同步没有完成。',
    retryAfterMs: result.retryAfterMs,
    requestId: envelope?.request_id,
  };
}
