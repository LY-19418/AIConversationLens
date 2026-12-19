/**
 * 本地预去重（BR-3.1、docs/09 §4 第 3 条、§8）。
 *
 * 只减少流量，不替代服务端的 dedupe_key 判断。规则：
 * 1. 有平台消息 ID：`pm:<id>:<role>`；
 * 2. 无平台消息 ID：`h:<内容指纹>:<同内容序号>`；
 * 3. 虚拟滚动会把同一条渲染两次（甚至连续两次），相邻 ≤2 条内出现相同内容指纹且角色相同 → 判为重复渲染，只留一条。
 *
 * 适配器传 RawMessage（camelCase），Background 传 SyncMessage（snake_case），
 * 因此用 accessor 取字段，避免为了复用而改契约对象。
 */
import type { MessageRole } from './types';
import { sha1Hex } from './hash';
import { normalizeForFingerprint } from './text';

export interface DedupeCandidate {
  role: MessageRole;
  content: string;
  platformMessageId: string | null;
}

export interface DedupeAccessor<T> {
  role: (item: T) => MessageRole;
  content: (item: T) => string;
  platformMessageId: (item: T) => string | null;
}

export const STANDARD_ACCESSOR: DedupeAccessor<DedupeCandidate> = {
  role: (item) => item.role,
  content: (item) => item.content,
  platformMessageId: (item) => item.platformMessageId,
};

export interface DedupeDropped<T> {
  item: T;
  reason: 'duplicate-key' | 'virtual-scroll';
  key: string;
}

export interface DedupeResult<T> {
  kept: T[];
  dropped: DedupeDropped<T>[];
}

export function contentFingerprint(content: string): string {
  return sha1Hex(normalizeForFingerprint(content));
}

/**
 * 生成一条消息的本地去重键。`ordinalAmongSameContent` 是「同内容出现的序号」，
 * 调用方按 DOM 顺序累加即可。
 */
export function dedupeKeyOf(
  candidate: { role: MessageRole; content: string; platformMessageId: string | null },
  ordinalAmongSameContent = 0,
): string {
  const platformId = (candidate.platformMessageId ?? '').trim();
  if (platformId.length > 0) return `pm:${platformId}:${candidate.role}`;
  return `h:${contentFingerprint(candidate.content)}:${candidate.role}:${ordinalAmongSameContent}`;
}

/** 虚拟滚动的重复块判断见 dedupeMessages 内的注释。 */

export function dedupeMessages<T extends DedupeCandidate>(items: readonly T[]): DedupeResult<T>;
export function dedupeMessages<T>(
  items: readonly T[],
  accessor: DedupeAccessor<T>,
): DedupeResult<T>;
export function dedupeMessages<T>(
  items: readonly T[],
  accessor?: DedupeAccessor<T>,
): DedupeResult<T> {
  const acc = (accessor ?? STANDARD_ACCESSOR) as DedupeAccessor<T>;

  const roleOf = (index: number): MessageRole => acc.role(items[index]);
  const fingerprintOf = (index: number): string => contentFingerprint(acc.content(items[index]));
  /** 两条是否同角色同内容 */
  const same = (a: number, b: number): boolean =>
    a >= 0 && b >= 0 && roleOf(a) === roleOf(b) && fingerprintOf(a) === fingerprintOf(b);
  /** 平台 ID 相同时交给键去重（reason 记为 duplicate-key），不按虚拟滚动处理 */
  const samePlatformId = (a: number, b: number): boolean => {
    const left = acc.platformMessageId(items[a]);
    const right = acc.platformMessageId(items[b]);
    return Boolean(left) && left === right;
  };

  /**
   * 先标出虚拟滚动引起的重复渲染：
   * 1. 相邻同角色同内容（同一节点被渲染两次）；
   * 2. 上一块（i-2, i-1）与当前块（i, i+1）完全相同的重复块。
   * 只按「连续重复的块」判断，避免把两次内容相同的正常提问（例如两次「继续」但回答不同）误删。
   */
  const virtualScrollDup = new Array<boolean>(items.length).fill(false);
  for (let i = 1; i < items.length; i += 1) {
    if (same(i, i - 1) && !samePlatformId(i, i - 1)) virtualScrollDup[i] = true;
  }
  for (let i = 2; i < items.length; i += 1) {
    if (virtualScrollDup[i]) continue;
    if (!same(i, i - 2) || samePlatformId(i, i - 2)) continue;
    const blockRepeats = i + 1 >= items.length || same(i + 1, i - 1);
    if (!blockRepeats) continue;
    virtualScrollDup[i] = true;
    if (i + 1 < items.length) virtualScrollDup[i + 1] = true;
  }

  const kept: T[] = [];
  const dropped: DedupeDropped<T>[] = [];
  const seenKeys = new Set<string>();
  const contentOrdinals = new Map<string, number>();

  items.forEach((item, index) => {
    const role = roleOf(index);
    const fingerprint = fingerprintOf(index);

    if (virtualScrollDup[index]) {
      dropped.push({ item, reason: 'virtual-scroll', key: `${role}:${fingerprint}` });
      return;
    }

    const roleFingerprint = `${role}:${fingerprint}`;
    const ordinal = contentOrdinals.get(roleFingerprint) ?? 0;
    contentOrdinals.set(roleFingerprint, ordinal + 1);

    const key = dedupeKeyOf(
      { role, content: acc.content(item), platformMessageId: acc.platformMessageId(item) },
      ordinal,
    );
    if (seenKeys.has(key)) {
      dropped.push({ item, reason: 'duplicate-key', key });
      return;
    }

    seenKeys.add(key);
    kept.push(item);
  });

  return { kept, dropped };
}

/** 跨多次采集的去重：过滤掉游标里已记录过的键。 */
export function filterAlreadySynced<T extends DedupeCandidate>(
  items: readonly T[],
  seenKeys: readonly string[],
): { fresh: T[]; skipped: number };
export function filterAlreadySynced<T>(
  items: readonly T[],
  seenKeys: readonly string[],
  accessor: DedupeAccessor<T>,
): { fresh: T[]; skipped: number };
export function filterAlreadySynced<T>(
  items: readonly T[],
  seenKeys: readonly string[],
  accessor?: DedupeAccessor<T>,
): { fresh: T[]; skipped: number } {
  if (seenKeys.length === 0) return { fresh: [...items], skipped: 0 };

  const acc = (accessor ?? STANDARD_ACCESSOR) as DedupeAccessor<T>;
  const seen = new Set(seenKeys);
  const contentOrdinals = new Map<string, number>();
  const fresh: T[] = [];
  let skipped = 0;

  for (const item of items) {
    const role = acc.role(item);
    const content = acc.content(item);
    const roleFingerprint = `${role}:${contentFingerprint(content)}`;
    const ordinal = contentOrdinals.get(roleFingerprint) ?? 0;
    contentOrdinals.set(roleFingerprint, ordinal + 1);
    const key = dedupeKeyOf({ role, content, platformMessageId: acc.platformMessageId(item) }, ordinal);
    if (seen.has(key)) {
      skipped += 1;
      continue;
    }
    fresh.push(item);
  }

  return { fresh, skipped };
}

/** 把本批实际发生的键并入游标，保持有上限。 */
export function rememberKeys<T extends DedupeCandidate>(
  existing: readonly string[],
  items: readonly T[],
  limit?: number,
): string[];
export function rememberKeys<T>(
  existing: readonly string[],
  items: readonly T[],
  limit: number | undefined,
  accessor: DedupeAccessor<T>,
): string[];
export function rememberKeys<T>(
  existing: readonly string[],
  items: readonly T[],
  limit = 4000,
  accessor?: DedupeAccessor<T>,
): string[] {
  const acc = (accessor ?? STANDARD_ACCESSOR) as DedupeAccessor<T>;
  const merged = new Set(existing);
  const contentOrdinals = new Map<string, number>();

  // 先按现有键里的同内容序号往后排，避免与历史键撞号
  for (const key of existing) {
    const match = /^h:([0-9a-f]+):([a-z]+):(\d+)$/.exec(key);
    if (match) {
      const role = match[2] as MessageRole;
      const ordinal = Number(match[3]) + 1;
      const fpKey = `${role}:${match[1]}`;
      contentOrdinals.set(fpKey, Math.max(contentOrdinals.get(fpKey) ?? 0, ordinal));
    }
  }

  for (const item of items) {
    const role = acc.role(item);
    const content = acc.content(item);
    const fpKey = `${role}:${contentFingerprint(content)}`;
    const ordinal = contentOrdinals.get(fpKey) ?? 0;
    contentOrdinals.set(fpKey, ordinal + 1);
    merged.add(dedupeKeyOf({ role, content, platformMessageId: acc.platformMessageId(item) }, ordinal));
  }

  return Array.from(merged).slice(-limit);
}
