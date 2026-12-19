/** 扩展自身上报的版本（docs/09 §15：只上报，不协商）。 */
export const DEFAULT_CLIENT_VERSION = '0.1.0';

/** 单批消息条数上限（docs/03 4.4.5）。 */
export const MAX_MESSAGES_PER_BATCH = 500;

/** 单条正文字节上限 64KB（docs/03 4.4.5）。 */
export const MAX_CONTENT_BYTES = 65536;

/** 单请求体上限 8MB（docs/03 4.4.5）。 */
export const MAX_REQUEST_BYTES = 8 * 1024 * 1024;

/** 为 JSON 结构预留的字节数（docs/09 §6 第 3 条）。 */
export const REQUEST_BYTES_RESERVE = 64 * 1024;

/** 退避参数（docs/09 §10.2）。 */
export const BACKOFF_BASE_MS = 2000;
export const BACKOFF_FACTOR = 2;
export const BACKOFF_MAX_MS = 60000;
export const BACKOFF_MAX_ATTEMPTS = 8;

/** 队列：单会话未完成批次上限（docs/09 §11 第 6 条）。 */
export const MAX_PENDING_BATCHES_PER_CONVERSATION = 100;

/** 告警闹钟名。 */
export const ALARM_FLUSH = 'acl.flush';
/** 一次性「尽快补传」闹钟（与周期闹钟分开，避免 when 与 periodInMinutes 混用）。 */
export const ALARM_FLUSH_SOON = 'acl.flush.soon';

/** 健康检查路径（A-01，根路径不带 /api/v1 前缀）。 */
export const HEALTH_PATH = '/health';
/** 同步路径（A-03）。 */
export const SYNC_PATH = '/api/v1/conversations/sync';
/**
 * 鉴权探针：任意 /api/v1 下的只读接口都会先过 Auth 中间件。
 * `/health` 不校验令牌，单测它会把「令牌错误」误报成「已连接」。
 */
export const AUTH_PROBE_PATH = '/api/v1/overview';

/** dom_locator.schema_version 固定 1（docs/03 2.8.3：结构变更时 +1）。 */
export const DOM_LOCATOR_SCHEMA_VERSION = 1;
