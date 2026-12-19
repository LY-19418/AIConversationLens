import type { CollectOutcome, SyncConversation, SyncMessage } from './types';

/**
 * Content Script ↔ Background ↔ Popup/Options 的消息协议。
 * 约束（docs/03 3.3、docs/09 §2）：任何一条消息都不携带 Token，也不返回 Token。
 */
export const MSG = {
  /** Content/Popup → Background：取脱敏后的运行状态 */
  GET_STATE: 'acl:get-state',
  /** Content → Background：取某会话的本地游标摘要（只读，不上报正文） */
  GET_CURSOR: 'acl:get-cursor',
  /** Content → Background：把已渲染消息交给队列 */
  SUBMIT_MESSAGES: 'acl:submit-messages',
  /** Popup → Background：请求立即补传队列 */
  FLUSH_QUEUE: 'acl:flush-queue',
  /** Popup/Options → Background：队列与统计快照 */
  QUEUE_STATUS: 'acl:queue-status',
  /** Content/Popup → Background：测试连接（会出网，仅在已同意后允许） */
  TEST_CONNECTION: 'acl:test-connection',
  /** Popup → Background：清空本地队列与游标（不删服务端数据） */
  CLEAR_LOCAL_DATA: 'acl:clear-local-data',
  /** Popup → Content：点「采集当前会话」 */
  RUN_COLLECT: 'acl:run-collect',
  /** Content → Background：恢复采集（只改本地暂停标记） */
  SET_PAUSED: 'acl:set-paused',
  /** Content → Background：打开设置 / 引导 / Web / 反馈入口 */
  OPEN_PAGE: 'acl:open-page',
  /** Popup → Content：取当前页会话标题与已渲染条数 */
  GET_PAGE_SUMMARY: 'acl:get-page-summary',
  /** Options/Onboarding → Background：设置或授权刚变更，请刷新状态与补传 */
  SETTINGS_CHANGED: 'acl:settings-changed',
  /** Background → Content：状态变化后刷新浮层 */
  STATE_CHANGED: 'acl:state-changed',
} as const;

export type OpenPageTarget = 'options' | 'onboarding' | 'web' | 'feedback' | 'deepseek';

/** 送给 Content Script 的脱敏状态：不含 Token。 */
export interface PublicState {
  consentGranted: boolean;
  collectEnabled: boolean;
  autoCollect: boolean;
  paused: boolean;
  tokenConfigured: boolean;
  serverUrl: string;
  webUrl: string;
  providerName: string;
  adapterVersion: string;
  queuePending: number;
  queueFailed: number;
  lastOutcome: CollectOutcome | null;
}

export interface SubmitMessagesPayload {
  conversation: SyncConversation;
  messages: SyncMessage[];
  adapterVersion: string;
  clientVersion: string;
  /** 本地游标（仅提示，服务端不信任） */
  baseSeqNo: number;
  collectedAt: string;
}

export interface QueueStatus {
  pending: number;
  inflight: number;
  failed: number;
  pausedFailed: number;
  done: number;
  paused: boolean;
  pausedReason: string | null;
}

export interface TestConnectionResult {
  ok: boolean;
  /** 面向用户的中文说明，不含 HTTP 状态码与内部字段名 */
  message: string;
  requestId?: string;
}

/** Popup 从 Content Script 拿到的页面摘要（不含正文）。 */
export interface PageSummary {
  isDeepSeek: boolean;
  /** 是否允许读取（已同意且已开启且未暂停） */
  readable: boolean;
  title: string;
  count: number;
}

/** Content 做上滚守卫用的游标摘要：只有计数与时间，不含正文与 Token。 */
export interface CursorSummary {
  /** 本地已同步（已入队）条数；0 表示从未同步 */
  syncedCount: number;
  maxSeqNo: number;
  lastCollectedAt: string | null;
  lastConflictAt: string | null;
  conflictCount: number;
}

export interface MessageResponse<T> {
  ok: boolean;
  data?: T;
  error?: string;
}

export type SubmitMessagesResult = MessageResponse<CollectOutcome>;
