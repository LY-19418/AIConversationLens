/**
 * 共享类型：严格镜像 docs/03 v1.3.0 第 4 章（A-03 请求/响应、2.8.3 dom_locator）。
 * 禁止在此新增或改名任何后端契约字段；内部结构（RawMessage、队列记录等）放本文件末尾的
 * 「扩展内部类型」区，不与 Sync* 混用，避免误传。
 */

export const PLATFORMS = ['deepseek', 'doubao', 'kimi'] as const;
export type PlatformCode = (typeof PLATFORMS)[number];

export const MESSAGE_ROLES = ['user', 'assistant', 'system'] as const;
export type MessageRole = (typeof MESSAGE_ROLES)[number];

export type ContentFormat = 'text' | 'markdown';

/** 03 2.8.3 dom_locator；schema_version / adapter_version / message_index / text_hash 为必填。 */
export interface DomLocator {
  schema_version: number;
  platform: PlatformCode;
  adapter_version: string;
  message_index: number;
  platform_message_id?: string | null;
  css_path?: string;
  testid?: string;
  text_hash: string;
  scroll_container?: string;
  collected_at: string;
}

/** 03 4.4.1 messages[] */
export interface SyncMessage {
  client_index: number;
  role: MessageRole;
  content: string;
  content_format: ContentFormat;
  platform_message_id: string | null;
  message_time: string | null;
  collected_at: string;
  is_incomplete: boolean;
  dom_locator: DomLocator;
}

/** 03 4.4.1 conversation */
export interface SyncConversation {
  platform: PlatformCode;
  platform_conversation_id: string;
  title: string;
  url: string;
  is_deleted_on_platform: boolean;
}

export interface SyncOptions {
  create_split_job: boolean;
  base_seq_no: number;
}

/** 03 A-03 请求体 */
export interface SyncRequest {
  client_version: string;
  adapter_version: string;
  collected_at: string;
  conversation: SyncConversation;
  messages: SyncMessage[];
  options: SyncOptions;
}

export type SyncResultStatus = 'inserted' | 'updated' | 'unchanged' | 'rejected';

export interface SyncResultItem {
  client_index: number;
  status: SyncResultStatus;
  message_id?: number | null;
  seq_no?: number | null;
  error_code?: number;
  error_message?: string;
}

export interface SyncBatchCount {
  received: number;
  inserted: number;
  updated: number;
  unchanged: number;
  rejected: number;
}

export interface SyncCursor {
  max_seq_no: number;
  last_message_at: string | null;
}

export interface SyncResponseData {
  conversation_id: number;
  conversation_created: boolean;
  idempotent_replay: boolean;
  batch: SyncBatchCount;
  results: SyncResultItem[];
  cursor: SyncCursor;
  split_job: { id: number; status: string } | null;
  conversation: { id: number; title: string; message_count: number; sync_state: string };
}

/** 03 4.1.1 统一响应包裹 */
export interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
  request_id?: string;
  details?: unknown;
}

/* ------------------------------------------------------------------ */
/* 扩展内部类型（不属于后端契约，不出现在请求体里）                     */
/* ------------------------------------------------------------------ */

/** 适配器从 DOM 读到的、尚未归一化的一条消息。 */
export interface RawMessage {
  role: MessageRole;
  /** 已做代码块/表格序列化的 markdown 或纯文本 */
  content: string;
  contentFormat: ContentFormat;
  /** 页面给的消息 ID，可为 null */
  platformMessageId: string | null;
  /** 页面展示时间，可为 null（不伪造当前时间） */
  messageTime: string | null;
  isIncomplete: boolean;
  /** DOM 顺序 0..n，去重前 */
  domIndex: number;
  cssPath?: string;
  testid?: string;
  scrollContainer?: string;
  /** 用于 text_hash 与本地去重的规范化文本 */
  textHash: string;
}

/** 适配器读到的会话外壳。 */
export interface RawConversation {
  platform: PlatformCode;
  platformConversationId: string;
  title: string;
  url: string;
}

/** 一次采集动作的结果（Content Script → Background → 浮层/Popup）。 */
export interface CollectOutcome {
  status:
    | 'synced'
    | 'partial'
    | 'failed'
    | 'unauthorized'
    | 'paused'
    | 'disabled'
    | 'no-messages'
    | 'insufficient'
    | 'error';
  received: number;
  inserted: number;
  updated: number;
  unchanged: number;
  rejected: number;
  message: string;
  errorCode?: number | string;
}

/** 同步统计（Popup / Options 展示用）。 */
export interface SyncStats {
  lastRunAt: string | null;
  lastOutcome: CollectOutcome | null;
  lastConversationTitle: string | null;
}
