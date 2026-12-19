/**
 * IndexedDB 队列存储（docs/09 §11）。
 * 数据库 `acl-sync`，object store `batches`。
 * 内存状态永远不是真相：所有队列写入先落库再发送，Service Worker 被回收后按库恢复。
 */

export const IDB_NAME = 'acl-sync';
export const IDB_VERSION = 1;
export const IDB_STORE = 'batches';

export type QueueStatusValue = 'pending' | 'inflight' | 'done' | 'failed' | 'paused_failed';

export interface QueueRecord {
  idempotencyKey: string;
  conversationKey: string;
  /** 原始请求体字符串；重试必须字节一致 */
  payloadJson: string;
  status: QueueStatusValue;
  attempt: number;
  nextAttemptAt: number;
  lastErrorCode: string | null;
  createdAt: number;
  updatedAt: number;
  messageCount: number;
  bytes: number;
  /** 进入暂停/失败后仍可用原 key 与 payload 重试（docs/09 §10、§12） */
  recoverable?: boolean;
  /** 最后一次可重试错误的退避时长，便于 Popup 说明与诊断 */
  lastRetryAfterMs?: number | null;
  /** 转为 paused_failed 的时间；保留可恢复状态的现场 */
  pausedAt?: number | null;
  /** 30011 已回滚过该批的本地计数，避免重复回滚 */
  cursorRolledBack?: boolean;
}

function requireIndexedDb(): IDBFactory {
  const factory = (globalThis as { indexedDB?: IDBFactory }).indexedDB;
  if (!factory) throw new Error('IDB_UNAVAILABLE');
  return factory;
}

let dbPromise: Promise<IDBDatabase> | null = null;

export function openQueueDb(): Promise<IDBDatabase> {
  if (dbPromise) return dbPromise;
  dbPromise = new Promise((resolve, reject) => {
    const request = requireIndexedDb().open(IDB_NAME, IDB_VERSION);
    request.onupgradeneeded = () => {
      const db = request.result;
      if (!db.objectStoreNames.contains(IDB_STORE)) {
        const store = db.createObjectStore(IDB_STORE, { keyPath: 'idempotencyKey' });
        store.createIndex('byConversation', 'conversationKey', { unique: false });
        store.createIndex('byStatus', 'status', { unique: false });
      }
    };
    request.onsuccess = () => resolve(request.result);
    request.onerror = () => reject(request.error ?? new Error('IDB_OPEN_FAILED'));
  });
  return dbPromise;
}

function txDone(tx: IDBTransaction): Promise<void> {
  return new Promise((resolve, reject) => {
    tx.oncomplete = () => resolve();
    tx.onerror = () => reject(tx.error ?? new Error('IDB_TX_FAILED'));
    tx.onabort = () => reject(tx.error ?? new Error('IDB_TX_ABORTED'));
  });
}

export async function putRecord(record: QueueRecord): Promise<void> {
  const db = await openQueueDb();
  const tx = db.transaction(IDB_STORE, 'readwrite');
  tx.objectStore(IDB_STORE).put(record);
  await txDone(tx);
}

export async function getRecord(key: string): Promise<QueueRecord | undefined> {
  const db = await openQueueDb();
  const tx = db.transaction(IDB_STORE, 'readonly');
  const request = tx.objectStore(IDB_STORE).get(key);
  const result = await new Promise<QueueRecord | undefined>((resolve, reject) => {
    request.onsuccess = () => resolve(request.result as QueueRecord | undefined);
    request.onerror = () => reject(request.error ?? new Error('IDB_GET_FAILED'));
  });
  await txDone(tx);
  return result;
}

export async function getAllRecords(): Promise<QueueRecord[]> {
  const db = await openQueueDb();
  const tx = db.transaction(IDB_STORE, 'readonly');
  const request = tx.objectStore(IDB_STORE).getAll();
  const result = await new Promise<QueueRecord[]>((resolve, reject) => {
    request.onsuccess = () => resolve((request.result ?? []) as QueueRecord[]);
    request.onerror = () => reject(request.error ?? new Error('IDB_GETALL_FAILED'));
  });
  await txDone(tx);
  return result;
}

export async function deleteRecord(key: string): Promise<void> {
  const db = await openQueueDb();
  const tx = db.transaction(IDB_STORE, 'readwrite');
  tx.objectStore(IDB_STORE).delete(key);
  await txDone(tx);
}

export async function clearAllRecords(): Promise<number> {
  const all = await getAllRecords();
  const db = await openQueueDb();
  const tx = db.transaction(IDB_STORE, 'readwrite');
  tx.objectStore(IDB_STORE).clear();
  await txDone(tx);
  return all.length;
}

/** 按会话保留终态记录的清理：done 只留最近 24h（docs/09 §11 第 2 条）。 */
export async function pruneDoneRecords(now = Date.now(), keepMs = 24 * 60 * 60 * 1000): Promise<number> {
  const all = await getAllRecords();
  const stale = all.filter((record) => record.status === 'done' && now - record.updatedAt > keepMs);
  for (const record of stale) await deleteRecord(record.idempotencyKey);
  return stale.length;
}

export function summarize(records: readonly QueueRecord[]): {
  pending: number;
  inflight: number;
  failed: number;
  pausedFailed: number;
  done: number;
} {
  const counts = { pending: 0, inflight: 0, failed: 0, pausedFailed: 0, done: 0 };
  for (const record of records) {
    switch (record.status) {
      case 'pending':
        counts.pending += 1;
        break;
      case 'inflight':
        counts.inflight += 1;
        break;
      case 'failed':
        counts.failed += 1;
        break;
      case 'paused_failed':
        counts.pausedFailed += 1;
        break;
      case 'done':
        counts.done += 1;
        break;
      default:
        break;
    }
  }
  return counts;
}
