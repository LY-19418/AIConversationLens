/**
 * chrome.storage.local 封装（开关 / 授权 / 游标 / 统计）。
 *
 * 安全边界（docs/03 3.3、docs/09 §2）：
 * 本文件**不包含**任何 Token 读写。Token 只在 `tokenStore.ts`，而 `tokenStore.ts`
 * 只允许 background/** 与 options/** 引用，Content Script 与适配器不得 import。
 * 该约束由 `npm run check:token-boundary` 在构建时强制检查。
 */
import type { PlatformCode, SyncStats } from './types';
import { DEFAULT_CLIENT_VERSION } from './constants';

export const STORAGE_KEYS = {
  consent: 'acl.consent.v1',
  settings: 'acl.settings.v1',
  stats: 'acl.stats.v1',
  queuePause: 'acl.queue-pause.v1',
  cursorPrefix: 'acl.cursor.',
} as const;

/** 隐私告知文案版本；文案变化时 +1，用户会被重新征求（docs/04 8.5）。 */
export const CONSENT_VERSION = '2026-12-15';

export interface ConsentRecord {
  granted: boolean;
  version: string;
  grantedAt: string | null;
}

export interface ExtensionSettings {
  serverUrl: string;
  webUrl: string;
  providerName: string;
  /** 按平台采集开关；M1 只有 deepseek 有适配器 */
  collectEnabled: Record<PlatformCode, boolean>;
  autoCollect: boolean;
  paused: boolean;
  clientVersion: string;
}

export interface ConversationCursor {
  maxSeqNo: number;
  /**
   * 本地已入队（≈ 已同步）条数，增量提交与上滚守卫都以它为准。
   * 30011 顺序冲突时按批次回滚，避免本地计数领先服务端。
   */
  lastCount: number;
  lastCollectedAt: string | null;
  /** 已入队的本地去重键（有上限，避免无限增长） */
  seenKeys: string[];
  /** 最近一次 30011 顺序冲突的时间（诊断与浮层提示用） */
  lastConflictAt?: string | null;
  /** 累计顺序冲突次数；只增不减，便于确认是否反复冲突 */
  conflictCount?: number;
}

export interface QueuePauseState {
  paused: boolean;
  reason: string | null;
  at: string | null;
}

/** 允许只改某一个平台的开关，其余平台保持原值。 */
export type SettingsPatch = Partial<Omit<ExtensionSettings, 'collectEnabled'>> & {
  collectEnabled?: Partial<Record<PlatformCode, boolean>>;
};

const SEEN_KEYS_LIMIT = 4000;

export const DEFAULT_SETTINGS: ExtensionSettings = {
  serverUrl: 'http://127.0.0.1:8080',
  webUrl: 'http://127.0.0.1:5173',
  providerName: '',
  collectEnabled: { deepseek: false, doubao: false, kimi: false },
  autoCollect: false,
  paused: false,
  clientVersion: DEFAULT_CLIENT_VERSION,
};

/** 无 chrome 环境（单元测试 / node 脚本）下的内存后备，避免模块导入即崩。 */
function createMemoryArea(): chrome.storage.StorageArea {
  const map = new Map<string, unknown>();
  const area = {
    get: async (keys?: string | string[] | Record<string, unknown> | null) => {
      if (keys == null) return Object.fromEntries(map);
      if (typeof keys === 'string') return map.has(keys) ? { [keys]: map.get(keys) } : {};
      if (Array.isArray(keys)) {
        const out: Record<string, unknown> = {};
        for (const k of keys) if (map.has(k)) out[k] = map.get(k);
        return out;
      }
      const out: Record<string, unknown> = {};
      for (const [k, def] of Object.entries(keys)) out[k] = map.has(k) ? map.get(k) : def;
      return out;
    },
    set: async (items: Record<string, unknown>) => {
      for (const [k, v] of Object.entries(items)) map.set(k, v);
    },
    remove: async (keys: string | string[]) => {
      for (const k of Array.isArray(keys) ? keys : [keys]) map.delete(k);
    },
    clear: async () => map.clear(),
  } as unknown as chrome.storage.StorageArea;
  return area;
}

let memoryArea: chrome.storage.StorageArea | null = null;

export function localArea(): chrome.storage.StorageArea {
  if (typeof chrome !== 'undefined' && chrome.storage?.local) return chrome.storage.local;
  if (!memoryArea) memoryArea = createMemoryArea();
  return memoryArea;
}

async function readOne<T>(key: string): Promise<T | undefined> {
  const got = await localArea().get(key);
  return got?.[key] as T | undefined;
}

export async function readConsent(): Promise<ConsentRecord> {
  const stored = await readOne<ConsentRecord>(STORAGE_KEYS.consent);
  if (!stored) return { granted: false, version: CONSENT_VERSION, grantedAt: null };
  return stored;
}

export async function writeConsent(record: ConsentRecord): Promise<void> {
  await localArea().set({ [STORAGE_KEYS.consent]: record });
}

/** 是否已同意**当前版本**的隐私告知。 */
export async function isConsentGranted(): Promise<boolean> {
  const consent = await readConsent();
  return consent.granted === true && consent.version === CONSENT_VERSION;
}

export async function readSettings(): Promise<ExtensionSettings> {
  const stored = await readOne<Partial<ExtensionSettings>>(STORAGE_KEYS.settings);
  if (!stored) return { ...DEFAULT_SETTINGS, collectEnabled: { ...DEFAULT_SETTINGS.collectEnabled } };
  return {
    ...DEFAULT_SETTINGS,
    ...stored,
    collectEnabled: { ...DEFAULT_SETTINGS.collectEnabled, ...(stored.collectEnabled ?? {}) },
  };
}

export async function writeSettings(patch: SettingsPatch): Promise<ExtensionSettings> {
  const current = await readSettings();
  const next: ExtensionSettings = {
    ...current,
    ...patch,
    collectEnabled: { ...current.collectEnabled, ...(patch.collectEnabled ?? {}) },
  };
  await localArea().set({ [STORAGE_KEYS.settings]: next });
  return next;
}

export function cursorKey(platform: PlatformCode, platformConversationId: string): string {
  return `${STORAGE_KEYS.cursorPrefix}${platform}:${platformConversationId}`;
}

export async function readCursor(
  platform: PlatformCode,
  platformConversationId: string,
): Promise<ConversationCursor> {
  const stored = await readOne<ConversationCursor>(cursorKey(platform, platformConversationId));
  return stored ?? { maxSeqNo: -1, lastCount: 0, lastCollectedAt: null, seenKeys: [] };
}

export async function writeCursor(
  platform: PlatformCode,
  platformConversationId: string,
  cursor: ConversationCursor,
): Promise<void> {
  const trimmed: ConversationCursor = {
    ...cursor,
    seenKeys: cursor.seenKeys.slice(-SEEN_KEYS_LIMIT),
  };
  await localArea().set({ [cursorKey(platform, platformConversationId)]: trimmed });
}

/**
 * 30011（seq 顺序冲突）后回滚本地计数：服务端整批回滚，本地的 lastCount 却已前移，
 * 会让上滚守卫误以为页面缺消息。这里只回滚计数，保留 seenKeys 与 maxSeqNo，
 * 下一次采集宁可多读几条（服务端按 dedupe_key 判重），也不丢消息。
 */
export async function rollbackCursorAdvance(
  platform: PlatformCode,
  platformConversationId: string,
  messageCount: number,
  now: Date = new Date(),
): Promise<ConversationCursor> {
  const cursor = await readCursor(platform, platformConversationId);
  const rollbackBy = Math.max(0, Math.min(cursor.lastCount, Math.trunc(messageCount)));
  const next: ConversationCursor = {
    ...cursor,
    lastCount: cursor.lastCount - rollbackBy,
    lastConflictAt: now.toISOString(),
    conflictCount: (cursor.conflictCount ?? 0) + 1,
  };
  await writeCursor(platform, platformConversationId, next);
  return next;
}

/** 清空所有会话游标（删除本地数据时用）。 */export async function clearAllCursors(): Promise<number> {
  const all = await localArea().get(null);
  const keys = Object.keys(all ?? {}).filter((k) => k.startsWith(STORAGE_KEYS.cursorPrefix));
  if (keys.length > 0) await localArea().remove(keys);
  return keys.length;
}

export async function readStats(): Promise<SyncStats> {
  const stored = await readOne<SyncStats>(STORAGE_KEYS.stats);
  return stored ?? { lastRunAt: null, lastOutcome: null, lastConversationTitle: null };
}

export async function writeStats(stats: SyncStats): Promise<void> {
  await localArea().set({ [STORAGE_KEYS.stats]: stats });
}

export async function readQueuePause(): Promise<QueuePauseState> {
  const stored = await readOne<QueuePauseState>(STORAGE_KEYS.queuePause);
  return stored ?? { paused: false, reason: null, at: null };
}

export async function writeQueuePause(state: QueuePauseState): Promise<void> {
  await localArea().set({ [STORAGE_KEYS.queuePause]: state });
}
