import type { ApiEnvelope, ApiErrorDetail } from './types';
import { getApiBase, getToken } from './auth';

/** 03 4.6 错误码 → 可直接展示的中文文案。前端按 code 分支，不解析 message。 */
export const ERROR_MESSAGES: Record<number, string> = {
  0: 'ok',
  10001: '请求参数不正确',
  10002: '请求格式无法解析',
  10003: '不支持的取值',
  10004: '内容长度超出限制',
  10005: '分页参数不正确',
  10006: '请求内容过大',
  20001: '缺少访问令牌',
  20002: '访问令牌不正确',
  20003: '来源不被允许',
  30001: '目标不存在',
  30002: '数据已被修改，请刷新后重试',
  30003: '当前状态不允许该操作',
  30004: '目录层级超出限制',
  30005: '一个问题的目录数量超出限制',
  30006: '已存在同名目录',
  30007: '系统目录不支持该操作',
  30008: '会话不存在或已被删除',
  30009: '单次同步的消息数量超出限制',
  30010: '幂等键已被用于不同内容',
  30011: '消息顺序冲突，请重试',
  30012: '任务不存在',
  30013: '任务当前不可重试',
  30014: '标题不符合要求',
  30015: '上一次同步仍在处理中',
  30016: '该片段不属于当前问题',
  30017: '该片段无需移出',
  30018: '该操作会产生空问题',
  30019: '原问题已不存在，无法完成该操作',
  40001: '模型服务暂时不可用',
  40002: '模型服务响应超时',
  40003: '问题整理结果无法解析',
  40004: '问题整理结果不符合要求',
  40005: '内容过长，超出模型上下文',
  40006: '模型调用过于频繁',
  40007: '缺少必需的 AI 技能配置',
  40008: '模型连续失败，已暂停自动处理',
  50001: '服务内部错误',
  50002: '数据访问失败',
  50003: '服务尚未就绪',
};

/** 网络层没有业务码，用 -1 与契约错误码区分。 */
export const NETWORK_ERROR_CODE = -1;

export const AUTH_REQUIRED_EVENT = 'lens:auth-required';

export class ApiError extends Error {
  readonly code: number;
  readonly requestId?: string;
  readonly details?: ApiErrorDetail[];
  readonly httpStatus?: number;

  constructor(
    code: number,
    message: string,
    options: { requestId?: string; details?: ApiErrorDetail[]; httpStatus?: number } = {},
  ) {
    super(message);
    this.name = 'ApiError';
    this.code = code;
    this.requestId = options.requestId;
    this.details = options.details;
    this.httpStatus = options.httpStatus;
  }
}

export function isAbortError(error: unknown): boolean {
  return error instanceof DOMException && error.name === 'AbortError';
}

function httpStatusToCode(status: number): number {
  switch (status) {
    case 400:
      return 10001;
    case 401:
      return 20001;
    case 403:
      return 20003;
    case 404:
      return 30001;
    case 409:
      return 30002;
    case 413:
      return 10006;
    case 422:
      return 10001;
    case 429:
      return 30015;
    case 502:
      return 40001;
    case 503:
      return 50003;
    case 504:
      return 40002;
    default:
      return 50001;
  }
}

function notifyAuthRequired(): void {
  if (window.location.pathname === '/settings') return;
  window.dispatchEvent(new CustomEvent(AUTH_REQUIRED_EVENT));
}

interface RequestOptions {
  method?: 'GET' | 'POST' | 'PATCH' | 'DELETE';
  body?: unknown;
  signal?: AbortSignal;
  /** false 时不带 Bearer（仅 health）。 */
  auth?: boolean;
  /** '/api/v1' 为业务接口；'' 用于根路径健康检查。 */
  prefix?: string;
}

export async function apiRequest<T>(path: string, options: RequestOptions = {}): Promise<T> {
  const auth = options.auth ?? true;
  const prefix = options.prefix ?? '/api/v1';
  const token = auth ? getToken() : '';

  if (auth && !token) {
    notifyAuthRequired();
    throw new ApiError(20001, ERROR_MESSAGES[20001]);
  }

  const headers: Record<string, string> = { Accept: 'application/json' };
  if (options.body !== undefined) headers['Content-Type'] = 'application/json; charset=utf-8';
  if (token) headers.Authorization = `Bearer ${token}`;

  let response: Response;
  try {
    response = await fetch(`${getApiBase().replace(/\/+$/, '')}${prefix}${path}`, {
      method: options.method ?? 'GET',
      headers,
      body: options.body === undefined ? undefined : JSON.stringify(options.body),
      signal: options.signal,
    });
  } catch (error) {
    if (isAbortError(error)) throw error;
    throw new ApiError(NETWORK_ERROR_CODE, '连不上本地服务，请确认服务已启动。');
  }

  let payload: ApiEnvelope<T> | null = null;
  try {
    payload = (await response.json()) as ApiEnvelope<T>;
  } catch {
    payload = null;
  }

  if (!response.ok || !payload || payload.code !== 0) {
    const code = payload?.code ?? httpStatusToCode(response.status);
    const message = ERROR_MESSAGES[code] ?? payload?.message ?? '操作失败，请稍后重试。';
    if (response.status === 401 || code === 20001 || code === 20002) notifyAuthRequired();
    throw new ApiError(code, message, {
      requestId: payload?.request_id,
      details: payload?.details,
      httpStatus: response.status,
    });
  }

  return payload.data;
}

export function toQueryString(params: Record<string, string | number | boolean | undefined | null>): string {
  const search = new URLSearchParams();
  for (const [key, value] of Object.entries(params)) {
    if (value === undefined || value === null || value === '') continue;
    search.set(key, String(value));
  }
  const text = search.toString();
  return text ? `?${text}` : '';
}
