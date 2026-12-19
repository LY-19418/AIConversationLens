import { ApiError, ERROR_MESSAGES } from '../api/client';
import type {
  CategorySource,
  CategoryTreeData,
  ConversationListData,
  ConversationListItem,
  DetachData,
  DetachRequest,
  DisplayStatus,
  JobDetail,
  JobListData,
  JobListQuery,
  JobRetryData,
  JobStatus,
  OverviewData,
  QuestionCategory,
  QuestionDetail,
  QuestionListItem,
  QuestionListQuery,
  QuestionOccurrence,
  QuestionPatchData,
  QuestionPatchRequest,
  QuestionSummary,
  RelinkData,
  ResplitData,
  ResplitJobRef,
  ResplitRequest,
} from '../api/types';
import { buildMockCategoryTree, CATEGORY_DEFS, categorySubtreeIds, categoryPath, getCategoryDef, UNCATEGORIZED_ID } from './categories';
import { buildAnswerPreview, buildShortAnswer, resolveAnswerGroup } from './answers';
import { MOCK_NOW, QUESTION_SEEDS } from './seeds';

const MINUTE = 60_000;
const DAY = 24 * 60 * MINUTE;
const DEFAULT_PAGE_SIZE = 50;

function isoAt(ms: number): string {
  return new Date(ms).toISOString();
}

function errorOf(code: number): ApiError {
  return new ApiError(code, ERROR_MESSAGES[code] ?? '操作失败，请稍后重试。');
}

const LIST_ITEMS: QuestionListItem[] = QUESTION_SEEDS.map((seed) => {
  const lastMs = MOCK_NOW - seed.minutesAgo * MINUTE;
  const primary = seed.categoryIds.length > 0 ? getCategoryDef(seed.categoryIds[0]) : undefined;
  return {
    id: seed.id,
    title: seed.title,
    summary: seed.summary,
    display_status: seed.status,
    primary_category: primary ? { id: primary.id, name: primary.name, path: categoryPath(primary.id) } : null,
    category_ids: seed.categoryIds,
    keywords: seed.keywords,
    occurrence_count: seed.occurrences,
    merged_occurrence_count: seed.occurrences > 1 ? seed.occurrences - 1 : 0,
    source_platforms: seed.platforms ?? ['deepseek'],
    last_discussed_at: isoAt(lastMs),
    title_is_manual: Boolean(seed.manualTitle),
    category_is_manual: Boolean(seed.manualCategory),
    created_at: isoAt(lastMs - 14 * DAY),
  };
});

const ITEM_BY_ID = new Map(LIST_ITEMS.map((item) => [item.id, item]));
const SEED_BY_ID = new Map(QUESTION_SEEDS.map((seed) => [seed.id, seed]));

function timeOf(item: QuestionListItem, sort: QuestionListQuery['sort']): number {
  const value = sort === 'created_at' ? item.created_at : item.last_discussed_at;
  return value ? Date.parse(value) : 0;
}

function compareItems(a: QuestionListItem, b: QuestionListItem, sort: QuestionListQuery['sort']): number {
  const byTime = timeOf(b, sort) - timeOf(a, sort);
  return byTime !== 0 ? byTime : b.id - a.id;
}

function filterItems(query: QuestionListQuery): QuestionListItem[] {
  let items = LIST_ITEMS.slice();

  if (query.category_id && query.category_id !== 0) {
    const ids = new Set(query.include_children === false ? [query.category_id] : categorySubtreeIds(query.category_id));
    items = items.filter((item) => item.category_ids.some((id) => ids.has(id)));
  }

  if (query.uncategorized) {
    items = items.filter((item) => item.category_ids.length === 0 || item.category_ids.includes(UNCATEGORIZED_ID));
  }

  if (query.q) {
    const needle = query.q.trim().toLowerCase();
    if (needle) {
      items = items.filter(
        (item) =>
          item.title.toLowerCase().includes(needle) ||
          item.keywords.some((keyword) => keyword.toLowerCase().includes(needle)),
      );
    }
  }

  if (query.display_status) {
    items = items.filter((item) => item.display_status === query.display_status);
  }

  return items.sort((a, b) => compareItems(a, b, query.sort));
}

function encodeCursor(timeMs: number, id: number): string {
  return btoa(`${timeMs}|${id}`);
}

function decodeCursor(cursor: string): { timeMs: number; id: number } {
  try {
    const text = atob(cursor);
    const match = /^(\d+)\|(\d+)$/.exec(text);
    if (!match) throw new Error('bad cursor');
    return { timeMs: Number(match[1]), id: Number(match[2]) };
  } catch {
    throw new ApiError(10005, '分页参数不正确');
  }
}

function paginate(
  items: QuestionListItem[],
  pageSize: number,
  cursor: string | undefined,
  sort: QuestionListQuery['sort'],
) {
  let remaining = items;
  if (cursor) {
    const { timeMs, id } = decodeCursor(cursor);
    remaining = items.filter((item) => {
      const itemTime = timeOf(item, sort);
      return itemTime < timeMs || (itemTime === timeMs && item.id < id);
    });
  }

  const pageItems = remaining.slice(0, pageSize);
  const hasMore = remaining.length > pageSize;
  const last = pageItems[pageItems.length - 1];
  return {
    items: pageItems,
    page: {
      page_size: pageSize,
      next_cursor: hasMore && last ? encodeCursor(timeOf(last, sort), last.id) : null,
      has_more: hasMore,
      ...(cursor ? {} : { total: items.length }),
    },
  };
}

function delay(ms: number, signal?: AbortSignal): Promise<void> {
  return new Promise((resolve, reject) => {
    if (signal?.aborted) {
      reject(new DOMException('Aborted', 'AbortError'));
      return;
    }
    const timer = setTimeout(resolve, ms);
    signal?.addEventListener(
      'abort',
      () => {
        clearTimeout(timer);
        reject(new DOMException('Aborted', 'AbortError'));
      },
      { once: true },
    );
  });
}

function platformConversation(
  platform: QuestionOccurrence['platform'],
  index: number,
  baseName: string,
): { title: string; url: string } {
  const suffixes = [`${baseName} 学习`, `${baseName} 随手记`, '旧项目复盘'];
  const suffix = suffixes[index] ?? `${baseName} 补充记录 ${index + 1}`;
  if (platform === 'doubao') {
    return { title: `豆包 · ${suffix}（构造样例）`, url: 'https://www.doubao.com/chat/sample-mock-0002' };
  }
  if (platform === 'kimi') {
    return { title: `Kimi · ${suffix}（构造样例）`, url: 'https://www.kimi.com/chat/sample-mock-0003' };
  }
  return { title: suffix, url: 'https://chat.deepseek.com/a/chat/s/sample-mock-0001' };
}

function buildDetail(item: QuestionListItem): QuestionDetail {
  const seed = SEED_BY_ID.get(item.id);
  if (!seed) throw errorOf(30001);

  const group = resolveAnswerGroup(item.category_ids);
  const fullAnswer = buildAnswerPreview(group, item.title);
  const shortAnswer = buildShortAnswer(group, item.title);
  const lastMs = item.last_discussed_at ? Date.parse(item.last_discussed_at) : MOCK_NOW;
  const baseName = item.category_ids.length > 0 ? getCategoryDef(item.category_ids[0])?.name ?? '未分类' : '未分类';

  const occurrences: QuestionOccurrence[] = Array.from({ length: item.occurrence_count }, (_, index) => {
    const platform = index === 0 ? 'deepseek' : seed.platforms?.[index] ?? 'deepseek';
    const answer = index === 0 ? fullAnswer : shortAnswer;
    const charCount = Array.from(answer).length;
    const mergedAt = index > 0 && item.merged_occurrence_count > 0 ? isoAt(lastMs) : null;
    const conversation = platformConversation(platform, index, baseName);
    const ask = seed.ask ?? `关于「${item.title}」，想确认一下具体做法和容易踩的坑。`;
    return {
      id: item.id * 10 + index,
      conversation_id: 7000 + item.id - 9000 + index,
      conversation_title: conversation.title,
      conversation_url: conversation.url,
      platform,
      start_seq_no: index * 12 + 2,
      end_seq_no: index * 12 + 7,
      question_content: index === 0 ? ask : `换个说法再问一次：${ask}`,
      answer_preview: answer,
      answer_preview_char_count: charCount,
      answer_preview_truncated: charCount > 600,
      answer_status: item.display_status === 'incomplete' && index === 0 ? 'incomplete' : 'complete',
      content_changed_at: null,
      merged_at: mergedAt,
      merge_score: mergedAt ? 0.873 : null,
      can_detach: Boolean(mergedAt) && item.occurrence_count > 1,
      discussed_at: isoAt(lastMs - index * 10 * DAY - index * 3_600_000),
    };
  });

  const categories = item.category_ids.map((id, index) => {
    const def = getCategoryDef(id);
    return {
      id,
      name: def?.name ?? '未分类',
      path: categoryPath(id),
      level: def?.level ?? 1,
      is_primary: index === 0,
      source: item.category_is_manual ? ('manual' as const) : ('auto' as const),
    };
  });

  return {
    id: item.id,
    title: item.title,
    title_source: item.title_is_manual ? 'manual' : 'ai',
    summary: item.summary,
    keywords: item.keywords,
    display_status: item.display_status,
    categories,
    occurrence_count: item.occurrence_count,
    merged_occurrence_count: item.merged_occurrence_count,
    first_discussed_at: occurrences[occurrences.length - 1]?.discussed_at ?? null,
    last_discussed_at: item.last_discussed_at,
    occurrences,
    occurrences_has_more: false,
    created_at: item.created_at,
    updated_at: item.last_discussed_at ?? item.created_at,
  };
}

/* ---------- 可变状态：支撑 A-10/A-12/A-17~A-20/A-22/A-23 的 Mock ---------- */

const DETAILS = new Map<number, QuestionDetail>();
const OCCURRENCE_OWNER = new Map<number, number>();
const MERGE_LOGS: Array<{
  occurrenceId: number;
  fromQuestionId: number;
  toQuestionId: number;
  action: 'detach' | 'relink';
}> = [];
let nextQuestionId = 10001;
let nextJobId = 201;

function registerDetail(detail: QuestionDetail): void {
  DETAILS.set(detail.id, detail);
  for (const occurrence of detail.occurrences) OCCURRENCE_OWNER.set(occurrence.id, detail.id);
}

function cloneDetail(detail: QuestionDetail): QuestionDetail {
  return {
    ...detail,
    keywords: [...detail.keywords],
    categories: detail.categories.map((item) => ({ ...item })),
    occurrences: detail.occurrences.map((item) => ({ ...item })),
  };
}

function cloneItem(item: QuestionListItem): QuestionListItem {
  return {
    ...item,
    category_ids: [...item.category_ids],
    keywords: [...item.keywords],
    source_platforms: [...item.source_platforms],
    primary_category: item.primary_category ? { ...item.primary_category } : null,
  };
}

function cloneJob(job: JobDetail): JobDetail {
  return { ...job, stats: job.stats ? { ...job.stats } : null };
}

function categoryItem(id: number, isPrimary: boolean, source: CategorySource): QuestionCategory {
  const def = getCategoryDef(id);
  return {
    id,
    name: def?.name ?? '未分类',
    path: categoryPath(id),
    level: def?.level ?? 1,
    is_primary: isPrimary,
    source,
  };
}

function platformsOf(detail: QuestionDetail): QuestionOccurrence['platform'][] {
  const result: QuestionOccurrence['platform'][] = [];
  for (const occurrence of detail.occurrences) {
    if (!result.includes(occurrence.platform)) result.push(occurrence.platform);
  }
  return result.length > 0 ? result : ['deepseek'];
}

function itemFromDetail(detail: QuestionDetail, base?: QuestionListItem): QuestionListItem {
  const primary = detail.categories.find((item) => item.is_primary) ?? detail.categories[0];
  return {
    id: detail.id,
    title: detail.title,
    summary: detail.summary,
    display_status: detail.display_status,
    primary_category: primary ? { id: primary.id, name: primary.name, path: primary.path } : null,
    category_ids: detail.categories.map((item) => item.id),
    keywords: [...detail.keywords],
    occurrence_count: detail.occurrence_count,
    merged_occurrence_count: detail.merged_occurrence_count,
    source_platforms: base?.source_platforms ?? platformsOf(detail),
    last_discussed_at: detail.last_discussed_at,
    title_is_manual: detail.title_source === 'manual',
    category_is_manual: detail.categories.some((item) => item.source === 'manual'),
    created_at: base?.created_at ?? detail.created_at,
  };
}

function upsertItemFromDetail(detail: QuestionDetail): void {
  const existing = ITEM_BY_ID.get(detail.id);
  const next = itemFromDetail(detail, existing);
  if (existing) {
    Object.assign(existing, next);
  } else {
    LIST_ITEMS.push(next);
    ITEM_BY_ID.set(next.id, next);
  }
}

function removeQuestion(id: number): void {
  const detail = DETAILS.get(id);
  if (detail) {
    for (const occurrence of detail.occurrences) {
      if (OCCURRENCE_OWNER.get(occurrence.id) === id) OCCURRENCE_OWNER.delete(occurrence.id);
    }
  }
  DETAILS.delete(id);
  ITEM_BY_ID.delete(id);
  const index = LIST_ITEMS.findIndex((item) => item.id === id);
  if (index >= 0) LIST_ITEMS.splice(index, 1);
}

function isManualQuestion(detail: QuestionDetail): boolean {
  return detail.title_source === 'manual' || detail.categories.some((item) => item.source === 'manual');
}

function refreshOccurrenceStats(detail: QuestionDetail): void {
  detail.occurrences.sort(
    (a, b) => Date.parse(b.discussed_at) - Date.parse(a.discussed_at) || b.id - a.id,
  );
  detail.occurrence_count = detail.occurrences.length;
  detail.merged_occurrence_count = detail.occurrences.filter((item) => item.merged_at).length;
  const times = detail.occurrences
    .map((item) => Date.parse(item.discussed_at))
    .filter((value) => Number.isFinite(value));
  detail.first_discussed_at = times.length > 0 ? isoAt(Math.min(...times)) : null;
  detail.last_discussed_at = times.length > 0 ? isoAt(Math.max(...times)) : null;
  for (const occurrence of detail.occurrences) {
    occurrence.can_detach = Boolean(occurrence.merged_at) && detail.occurrence_count > 1;
  }
  detail.updated_at = isoAt(Date.now());
}

function validateManualTitleMock(raw: string): string {
  if (/[\r\n]/.test(raw)) throw new ApiError(10001, '请求参数不正确');
  const title = raw.trim();
  const count = Array.from(title).length;
  if (count === 0 || count > 40) throw new ApiError(10001, '请求参数不正确');
  if (/^\p{Nd}+$/u.test(title)) throw new ApiError(10001, '请求参数不正确');
  return title;
}

function resolveCategorySelection(ids: number[], source: CategorySource): QuestionCategory[] {
  if (ids.length > 2) throw errorOf(30005);
  for (const id of ids) {
    if (!getCategoryDef(id)) throw errorOf(30001);
  }
  if (ids.length === 0) return [categoryItem(UNCATEGORIZED_ID, true, source)];
  return ids.map((id, index) => categoryItem(id, index === 0, source));
}

for (const item of LIST_ITEMS) registerDetail(buildDetail(item));

function computeTree(): CategoryTreeData {
  const direct = new Map<number, number>();
  const withChildren = new Map<number, number>();
  for (const item of LIST_ITEMS) {
    const ids = item.category_ids.length > 0 ? item.category_ids : [UNCATEGORIZED_ID];
    for (const def of CATEGORY_DEFS) {
      if (ids.includes(def.id)) direct.set(def.id, (direct.get(def.id) ?? 0) + 1);
      const subtree = categorySubtreeIds(def.id);
      if (ids.some((id) => subtree.includes(id))) {
        withChildren.set(def.id, (withChildren.get(def.id) ?? 0) + 1);
      }
    }
  }
  return {
    tree: buildMockCategoryTree(direct, withChildren),
    uncategorized_id: UNCATEGORIZED_ID,
  };
}

function buildMockSummary(items: QuestionListItem[]): QuestionSummary {
  const count = (status: DisplayStatus) => items.filter((item) => item.display_status === status).length;
  return {
    total: items.length,
    processing: count('processing'),
    ready: count('ready'),
    needs_retry: count('needs_retry'),
    incomplete: count('incomplete'),
  };
}

export async function mockFetchQuestions(
  query: QuestionListQuery,
  signal?: AbortSignal,
): Promise<{ items: QuestionListItem[]; page: { page_size: number; next_cursor: string | null; has_more: boolean; total?: number }; summary: QuestionSummary }> {
  await delay(140 + (query.cursor ? 60 : 0), signal);
  const pageSize = query.page_size ?? DEFAULT_PAGE_SIZE;
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) {
    throw new ApiError(10005, '分页参数不正确');
  }
  const filtered = filterItems(query);
  const paged = paginate(filtered, pageSize, query.cursor, query.sort);
  return {
    items: paged.items.map(cloneItem),
    page: paged.page,
    summary: buildMockSummary(filtered),
  };
}

export async function mockFetchQuestionDetail(id: number, signal?: AbortSignal): Promise<QuestionDetail> {
  await delay(120, signal);
  const detail = DETAILS.get(id);
  if (!detail) throw errorOf(30001);
  return cloneDetail(detail);
}

export async function mockFetchCategories(signal?: AbortSignal): Promise<CategoryTreeData> {
  await delay(100, signal);
  return computeTree();
}

const CONVERSATIONS: ConversationListItem[] = [
  {
    id: 7001,
    platform: 'deepseek',
    title: 'Gin 中间件与 GORM 关联查询',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0001',
    message_count: 120,
    question_count: 3,
    last_message_at: isoAt(MOCK_NOW - 2 * 3_600_000),
    last_synced_at: isoAt(MOCK_NOW - 1 * 3_600_000),
    sync_state: 'synced',
    sync_error_code: null,
    split_state: 'done',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 20 * DAY),
  },
  {
    id: 7002,
    platform: 'deepseek',
    title: 'React 状态管理梳理',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0002',
    message_count: 64,
    question_count: 2,
    last_message_at: isoAt(MOCK_NOW - 5 * 3_600_000),
    last_synced_at: isoAt(MOCK_NOW - 4 * 3_600_000),
    sync_state: 'synced',
    sync_error_code: null,
    split_state: 'done',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 18 * DAY),
  },
  {
    id: 7003,
    platform: 'deepseek',
    title: 'MySQL 索引优化记录',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0003',
    message_count: 88,
    question_count: 4,
    last_message_at: isoAt(MOCK_NOW - 26 * 3_600_000),
    last_synced_at: isoAt(MOCK_NOW - 25 * 3_600_000),
    sync_state: 'partial',
    sync_error_code: '10004',
    split_state: 'running',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 30 * DAY),
  },
  {
    id: 7004,
    platform: 'deepseek',
    title: '旧项目复盘',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0004',
    message_count: 210,
    question_count: 6,
    last_message_at: isoAt(MOCK_NOW - 3 * DAY),
    last_synced_at: isoAt(MOCK_NOW - 3 * DAY),
    sync_state: 'failed',
    sync_error_code: '10004',
    split_state: 'failed',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 40 * DAY),
  },
  {
    id: 7005,
    platform: 'deepseek',
    title: '未命名会话',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0005',
    message_count: 12,
    question_count: 0,
    last_message_at: isoAt(MOCK_NOW - 5 * DAY),
    last_synced_at: isoAt(MOCK_NOW - 5 * DAY),
    sync_state: 'synced',
    sync_error_code: null,
    split_state: 'none',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 5 * DAY),
  },
  {
    id: 7006,
    platform: 'deepseek',
    title: 'AI Prompt 调试',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0006',
    message_count: 46,
    question_count: 3,
    last_message_at: isoAt(MOCK_NOW - 7 * 3_600_000),
    last_synced_at: null,
    sync_state: 'syncing',
    sync_error_code: null,
    split_state: 'queued',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 9 * DAY),
  },
  {
    id: 7007,
    platform: 'deepseek',
    title: '读书笔记与写作',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0007',
    message_count: 30,
    question_count: 2,
    last_message_at: isoAt(MOCK_NOW - 9 * DAY),
    last_synced_at: null,
    sync_state: 'pending',
    sync_error_code: null,
    split_state: 'none',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 9 * DAY),
  },
  {
    id: 7008,
    platform: 'deepseek',
    title: '工具链踩坑合集',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0008',
    message_count: 72,
    question_count: 5,
    last_message_at: isoAt(MOCK_NOW - 4 * DAY),
    last_synced_at: isoAt(MOCK_NOW - 4 * DAY),
    sync_state: 'synced',
    sync_error_code: null,
    split_state: 'done',
    is_platform_deleted: false,
    created_at: isoAt(MOCK_NOW - 22 * DAY),
  },
];

/* ---------- A-10 / A-12：编辑与重新拆分 ---------- */

export async function mockPatchQuestion(
  id: number,
  payload: QuestionPatchRequest,
  signal?: AbortSignal,
): Promise<QuestionPatchData> {
  await delay(160, signal);
  const detail = DETAILS.get(id);
  if (!detail) throw errorOf(30001);
  if (payload.title === undefined && payload.category_ids === undefined) {
    throw new ApiError(10001, ERROR_MESSAGES[10001]);
  }

  const nextTitle = payload.title !== undefined ? validateManualTitleMock(payload.title) : detail.title;
  const nextTitleSource = payload.title !== undefined ? 'manual' : detail.title_source;
  const nextCategories =
    payload.category_ids !== undefined
      ? resolveCategorySelection([...new Set(payload.category_ids)], 'manual')
      : detail.categories;

  if (
    payload.expected_updated_at !== undefined &&
    payload.expected_updated_at.trim() !== '' &&
    Date.parse(payload.expected_updated_at) !== Date.parse(detail.updated_at)
  ) {
    throw errorOf(30002);
  }

  detail.title = nextTitle;
  detail.title_source = nextTitleSource;
  detail.categories = nextCategories.map((item) => ({ ...item }));
  detail.updated_at = isoAt(Date.now());
  upsertItemFromDetail(detail);

  const categorySource: CategorySource = detail.categories.some((item) => item.source === 'manual')
    ? 'manual'
    : 'auto';
  return {
    id: detail.id,
    title: detail.title,
    title_source: detail.title_source,
    categories: detail.categories.map((item) => ({ ...item })),
    category_source: categorySource,
    updated_at: detail.updated_at,
  };
}

function toResplitJobRef(job: JobDetail): ResplitJobRef {
  return {
    id: job.id,
    conversation_id: job.conversation_id,
    job_type: 'resplit',
    status: job.status === 'running' ? 'running' : 'queued',
    from_seq_no: job.from_seq_no,
    to_seq_no: job.to_seq_no,
    attempt: job.attempt,
    max_attempts: job.max_attempts,
    created_at: job.created_at,
  };
}

interface ResplitBackup {
  items: QuestionListItem[];
  details: QuestionDetail[];
}

const RESPLIT_BACKUPS = new Map<number, ResplitBackup>();

function scheduleJobSuccess(jobId: number, delayMs: number): void {
  const timer = setTimeout(() => {
    const index = JOBS.findIndex((item) => item.id === jobId);
    if (index < 0) return;
    const current = JOBS[index];
    if (current.status !== 'queued' && current.status !== 'running') return;

    const backup = RESPLIT_BACKUPS.get(jobId);
    if (backup) {
      for (let i = 0; i < backup.items.length; i += 1) {
        const item = backup.items[i];
        const detail = backup.details[i];
        item.display_status = 'ready';
        detail.display_status = 'ready';
        detail.updated_at = isoAt(Date.now());
        LIST_ITEMS.push(item);
        ITEM_BY_ID.set(item.id, item);
        registerDetail(detail);
      }
      RESPLIT_BACKUPS.delete(jobId);
    }

    const finished = Date.now();
    JOBS[index] = {
      ...current,
      status: 'succeeded',
      attempt: Math.max(1, current.attempt + 1),
      error_code: null,
      error_message: null,
      started_at: current.started_at ?? isoAt(finished - delayMs),
      finished_at: isoAt(finished),
      duration_ms: delayMs,
      stats: current.stats ?? { segments: backup?.items.length ?? 1, degraded: false },
      can_retry: false,
    };
  }, delayMs);
  const maybeTimer = timer as unknown as { unref?: () => void };
  if (typeof maybeTimer.unref === 'function') maybeTimer.unref();
}

export async function mockResplitQuestion(
  id: number,
  _body: ResplitRequest = {},
  signal?: AbortSignal,
): Promise<ResplitData> {
  await delay(160, signal);
  const detail = DETAILS.get(id);
  if (!detail) throw errorOf(30001);
  const conversationId = detail.occurrences[0]?.conversation_id;
  if (conversationId === undefined) throw errorOf(30013);
  const conversation = CONVERSATIONS.find((item) => item.id === conversationId);
  if (conversation && conversation.message_count === 0) throw errorOf(30013);

  const active = JOBS.find(
    (job) =>
      job.conversation_id === conversationId && (job.status === 'queued' || job.status === 'running'),
  );
  if (active) {
    return {
      idempotent: true,
      job: toResplitJobRef(active),
      removed_questions: 0,
      kept_questions: 0,
    };
  }

  const affected = LIST_ITEMS.filter((item) => {
    const current = DETAILS.get(item.id);
    return current?.occurrences[0]?.conversation_id === conversationId;
  });
  const kept = affected.filter((item) => {
    const current = DETAILS.get(item.id);
    return current ? isManualQuestion(current) : false;
  });
  const removed = affected.filter((item) => !kept.includes(item));

  const backup: ResplitBackup = {
    items: removed.map(cloneItem),
    details: removed.map((item) => cloneDetail(DETAILS.get(item.id) as QuestionDetail)),
  };
  for (const item of removed) removeQuestion(item.id);

  const job: JobDetail = {
    id: nextJobId++,
    conversation_id: conversationId,
    job_type: 'resplit',
    status: 'queued',
    attempt: 0,
    max_attempts: 3,
    from_seq_no: 0,
    to_seq_no: Math.max(0, ...detail.occurrences.map((item) => item.end_seq_no)),
    error_code: null,
    error_message: null,
    provider: 'mock',
    model: 'mock-deterministic',
    prompt_version: 'seg-1.1.0',
    skill_version: '1.1.0',
    stats: null,
    created_at: isoAt(Date.now()),
    started_at: null,
    finished_at: null,
    duration_ms: null,
    can_retry: false,
  };
  JOBS.push(job);
  if (backup.items.length > 0) RESPLIT_BACKUPS.set(job.id, backup);
  scheduleJobSuccess(job.id, 3500);

  return {
    idempotent: false,
    job: toResplitJobRef(job),
    removed_questions: removed.length,
    kept_questions: kept.length,
  };
}

/* ---------- A-22 / A-23：移出与重新关联 ---------- */

export async function mockDetachOccurrence(
  questionId: number,
  occurrenceId: number,
  body: DetachRequest = {},
  signal?: AbortSignal,
): Promise<DetachData> {
  await delay(180, signal);
  const from = DETAILS.get(questionId);
  if (!from) throw errorOf(30001);
  const owner = OCCURRENCE_OWNER.get(occurrenceId);
  if (owner === undefined) throw errorOf(30001);

  if (owner !== questionId) {
    const logged = MERGE_LOGS.some(
      (log) =>
        log.occurrenceId === occurrenceId &&
        log.fromQuestionId === questionId &&
        log.action === 'detach',
    );
    if (!logged) throw errorOf(30016);
    const currentOwner = DETAILS.get(owner);
    return {
      new_question_id: owner,
      occurrence_id: occurrenceId,
      from_question_id: questionId,
      already_detached: true,
      inherited: { title: false, summary: false, categories: 0 },
      from_question_occurrence_count: currentOwner?.occurrence_count ?? 0,
    };
  }

  const occurrence = from.occurrences.find((item) => item.id === occurrenceId);
  if (!occurrence) throw errorOf(30001);
  if (!occurrence.merged_at || from.occurrence_count <= 1) throw errorOf(30017);

  const nextTitle = body.title !== undefined ? validateManualTitleMock(body.title) : from.title;
  const nextTitleSource = body.title !== undefined ? 'manual' : from.title_source;
  const nextCategories =
    body.category_ids !== undefined
      ? resolveCategorySelection([...new Set(body.category_ids)], 'manual')
      : from.categories.map((item) => ({ ...item }));

  const nowIso = isoAt(Date.now());
  const newId = nextQuestionId++;
  // A-22 步骤 6：新问题的片段置 merged_at=NULL、merge_score 保留原值。
  const moved: QuestionOccurrence = {
    ...occurrence,
    merged_at: null,
    can_detach: false,
  };
  from.occurrences = from.occurrences.filter((item) => item.id !== occurrenceId);
  refreshOccurrenceStats(from);
  upsertItemFromDetail(from);

  const newDetail: QuestionDetail = {
    id: newId,
    title: nextTitle,
    title_source: nextTitleSource,
    summary: from.summary,
    keywords: [...from.keywords],
    display_status: 'ready',
    categories: nextCategories.map((item, index) => ({
      ...item,
      is_primary: index === 0,
    })),
    occurrence_count: 1,
    merged_occurrence_count: 0,
    first_discussed_at: moved.discussed_at,
    last_discussed_at: moved.discussed_at,
    occurrences: [moved],
    occurrences_has_more: false,
    created_at: nowIso,
    updated_at: nowIso,
  };
  registerDetail(newDetail);
  upsertItemFromDetail(newDetail);

  MERGE_LOGS.push({
    occurrenceId,
    fromQuestionId: questionId,
    toQuestionId: newId,
    action: 'detach',
  });

  return {
    new_question_id: newId,
    occurrence_id: occurrenceId,
    from_question_id: questionId,
    already_detached: false,
    inherited: {
      title: body.title === undefined,
      summary: true,
      categories: body.category_ids === undefined ? nextCategories.length : 0,
    },
    from_question_occurrence_count: from.occurrence_count,
  };
}

export async function mockRelinkOccurrence(
  questionId: number,
  occurrenceId: number,
  targetQuestionId: number,
  signal?: AbortSignal,
): Promise<RelinkData> {
  await delay(180, signal);
  if (!Number.isInteger(targetQuestionId) || targetQuestionId <= 0) {
    throw new ApiError(10001, ERROR_MESSAGES[10001]);
  }
  const owner = OCCURRENCE_OWNER.get(occurrenceId);
  if (owner === undefined) throw errorOf(30001);

  const source = DETAILS.get(questionId);
  const target = DETAILS.get(targetQuestionId);
  if (!target) {
    const hadLog = MERGE_LOGS.some(
      (log) =>
        log.occurrenceId === occurrenceId &&
        log.fromQuestionId === targetQuestionId &&
        (log.action === 'detach' || log.action === 'relink'),
    );
    if (hadLog) throw errorOf(30019);
    throw errorOf(30001);
  }
  if (!source) throw errorOf(30019);

  if (owner === targetQuestionId) {
    return {
      occurrence_id: occurrenceId,
      from_question_id: questionId,
      to_question_id: targetQuestionId,
      already_linked: true,
      source_question_deleted: false,
      target_occurrence_count: target.occurrence_count,
    };
  }
  if (owner !== questionId) throw errorOf(30016);

  const index = source.occurrences.findIndex((item) => item.id === occurrenceId);
  if (index < 0) throw errorOf(30001);
  const [moved] = source.occurrences.splice(index, 1);
  const nowIso = isoAt(Date.now());
  const relinked: QuestionOccurrence = {
    ...moved,
    merged_at: nowIso,
    merge_score: null,
    can_detach: false,
  };

  refreshOccurrenceStats(source);
  target.occurrences = [relinked, ...target.occurrences];
  refreshOccurrenceStats(target);
  OCCURRENCE_OWNER.set(occurrenceId, targetQuestionId);
  upsertItemFromDetail(target);

  let sourceDeleted = false;
  if (source.occurrence_count === 0) {
    removeQuestion(questionId);
    sourceDeleted = true;
  } else {
    upsertItemFromDetail(source);
  }

  MERGE_LOGS.push({
    occurrenceId,
    fromQuestionId: questionId,
    toQuestionId: targetQuestionId,
    action: 'relink',
  });

  return {
    occurrence_id: occurrenceId,
    from_question_id: questionId,
    to_question_id: targetQuestionId,
    already_linked: false,
    source_question_deleted: sourceDeleted,
    target_occurrence_count: target.occurrence_count,
  };
}

/* ---------- A-17 / A-18 / A-19：任务 ---------- */

function seedJob(input: {
  id: number;
  conversationId: number;
  jobType: 'split' | 'resplit';
  status: JobStatus;
  attempt: number;
  from: number;
  to: number;
  createdMinutesAgo: number;
  durationMs?: number;
  errorCode?: string | null;
  errorMessage?: string | null;
  stats?: JobDetail['stats'];
}): JobDetail {
  const created = MOCK_NOW - input.createdMinutesAgo * MINUTE;
  const terminal = input.status !== 'queued' && input.status !== 'running';
  const started = input.status === 'queued' ? null : created + 2_000;
  const finished = terminal ? (started ?? created) + (input.durationMs ?? 0) : null;
  return {
    id: input.id,
    conversation_id: input.conversationId,
    job_type: input.jobType,
    status: input.status,
    attempt: input.attempt,
    max_attempts: 3,
    from_seq_no: input.from,
    to_seq_no: input.to,
    error_code: input.errorCode ?? null,
    error_message: input.errorMessage ?? null,
    provider: 'mock',
    model: 'mock-deterministic',
    prompt_version: 'seg-1.1.0',
    skill_version: '1.1.0',
    stats: input.stats ?? null,
    created_at: isoAt(created),
    started_at: started === null ? null : isoAt(started),
    finished_at: finished === null ? null : isoAt(finished),
    duration_ms: input.durationMs ?? null,
    can_retry: input.status === 'failed' || input.status === 'partial',
  };
}

const JOBS: JobDetail[] = [
  seedJob({
    id: 108,
    conversationId: 7007,
    jobType: 'resplit',
    status: 'canceled',
    attempt: 1,
    from: 0,
    to: 8,
    createdMinutesAgo: 500,
    durationMs: 30,
    stats: { segments: 0 },
  }),
  seedJob({
    id: 107,
    conversationId: 7005,
    jobType: 'split',
    status: 'skipped',
    attempt: 1,
    from: 0,
    to: 0,
    createdMinutesAgo: 400,
    durationMs: 12,
    stats: { segments: 0, reason: 'no_content' },
  }),
  seedJob({
    id: 106,
    conversationId: 7006,
    jobType: 'split',
    status: 'queued',
    attempt: 0,
    from: 0,
    to: 9,
    createdMinutesAgo: 10,
  }),
  seedJob({
    id: 105,
    conversationId: 7001,
    jobType: 'split',
    status: 'partial',
    attempt: 2,
    from: 12,
    to: 18,
    createdMinutesAgo: 170,
    durationMs: 4210,
    errorCode: '40003',
    errorMessage: '问题整理结果无法解析',
    stats: { segments: 1, degraded: true, partial: true },
  }),
  seedJob({
    id: 104,
    conversationId: 7004,
    jobType: 'split',
    status: 'failed',
    attempt: 3,
    from: 0,
    to: 20,
    createdMinutesAgo: 3000,
    durationMs: 8210,
    errorCode: '40004',
    errorMessage: '问题整理结果不符合要求',
    stats: { segments: 1, degraded: true },
  }),
  seedJob({
    id: 103,
    conversationId: 7003,
    jobType: 'split',
    status: 'running',
    attempt: 1,
    from: 0,
    to: 15,
    createdMinutesAgo: 20,
  }),
  seedJob({
    id: 102,
    conversationId: 7002,
    jobType: 'split',
    status: 'succeeded',
    attempt: 1,
    from: 0,
    to: 9,
    createdMinutesAgo: 210,
    durationMs: 2980,
    stats: { segments: 2, degraded: false },
  }),
  seedJob({
    id: 101,
    conversationId: 7001,
    jobType: 'split',
    status: 'succeeded',
    attempt: 1,
    from: 0,
    to: 11,
    createdMinutesAgo: 190,
    durationMs: 3120,
    stats: { segments: 2, degraded: false },
  }),
];

// Mock 的“后台处理中”任务会在几秒后完成，让概览轮询自然停下并触发列表刷新。
scheduleJobSuccess(103, 6000);
scheduleJobSuccess(106, 8000);

const JOB_STATUSES: JobStatus[] = [
  'queued',
  'running',
  'succeeded',
  'partial',
  'failed',
  'skipped',
  'canceled',
];

export async function mockFetchJobs(query: JobListQuery, signal?: AbortSignal): Promise<JobListData> {
  await delay(110, signal);
  const statuses = query.status ?? [];
  if (statuses.some((status) => !JOB_STATUSES.includes(status))) throw errorOf(10001);
  if (
    query.conversation_id !== undefined &&
    (!Number.isInteger(query.conversation_id) || query.conversation_id <= 0)
  ) {
    throw errorOf(10001);
  }
  const pageSize = query.page_size ?? DEFAULT_PAGE_SIZE;
  if (!Number.isInteger(pageSize) || pageSize < 1 || pageSize > 100) throw errorOf(10005);

  const filtered = JOBS.filter(
    (job) =>
      (query.conversation_id === undefined || job.conversation_id === query.conversation_id) &&
      (statuses.length === 0 || statuses.includes(job.status)),
  ).sort((a, b) => Date.parse(b.created_at) - Date.parse(a.created_at) || b.id - a.id);

  let remaining = filtered;
  if (query.cursor) {
    const { timeMs, id } = decodeCursor(query.cursor);
    remaining = filtered.filter((job) => {
      const time = Date.parse(job.created_at);
      return time < timeMs || (time === timeMs && job.id < id);
    });
  }
  const pageItems = remaining.slice(0, pageSize);
  const hasMore = remaining.length > pageSize;
  const last = pageItems[pageItems.length - 1];
  return {
    items: pageItems.map(cloneJob),
    page: {
      page_size: pageSize,
      next_cursor: hasMore && last ? encodeCursor(Date.parse(last.created_at), last.id) : null,
      has_more: hasMore,
      ...(query.cursor ? {} : { total: filtered.length }),
    },
  };
}

export async function mockFetchJob(id: number, signal?: AbortSignal): Promise<JobDetail> {
  await delay(100, signal);
  const job = JOBS.find((item) => item.id === id);
  if (!job) throw errorOf(30012);
  return cloneJob(job);
}

export async function mockRetryJob(id: number, signal?: AbortSignal): Promise<JobRetryData> {
  await delay(140, signal);
  const index = JOBS.findIndex((item) => item.id === id);
  if (index < 0) throw errorOf(30012);
  const job = JOBS[index];
  if (job.status === 'queued' || job.status === 'running') {
    return { idempotent: true, job: cloneJob(job) };
  }
  if (job.status !== 'failed' && job.status !== 'partial') throw errorOf(30013);

  const updated: JobDetail = {
    ...job,
    status: 'queued',
    attempt: 0,
    error_code: null,
    error_message: null,
    stats: null,
    started_at: null,
    finished_at: null,
    duration_ms: null,
    can_retry: false,
  };
  JOBS[index] = updated;
  scheduleJobSuccess(updated.id, 1500);
  return { idempotent: false, job: cloneJob(updated) };
}

/* ---------- A-20：概览 ---------- */

export async function mockFetchOverview(signal?: AbortSignal): Promise<OverviewData> {
  await delay(90, signal);
  const processingConversations = new Set(
    JOBS.filter((job) => job.status === 'queued' || job.status === 'running').map(
      (job) => job.conversation_id,
    ),
  );
  const countStatus = (status: DisplayStatus) =>
    LIST_ITEMS.filter((item) => item.display_status === status).length;
  const countSync = (state: ConversationListItem['sync_state']) =>
    CONVERSATIONS.filter((item) => item.sync_state === state).length;
  const syncedTimes = CONVERSATIONS.map((item) => item.last_synced_at)
    .filter((value): value is string => Boolean(value))
    .sort((a, b) => Date.parse(b) - Date.parse(a));

  return {
    conversation_count: CONVERSATIONS.length,
    question_count: LIST_ITEMS.length,
    processing_count: processingConversations.size,
    needs_retry_count: countStatus('needs_retry'),
    sync_pending_count: countSync('pending'),
    sync_syncing_count: countSync('syncing'),
    sync_failed_count: countSync('failed'),
    sync_partial_count: countSync('partial'),
    incomplete_count: countStatus('incomplete'),
    uncategorized_count: LIST_ITEMS.filter(
      (item) =>
        item.category_ids.length === 0 ||
        item.primary_category?.id === UNCATEGORIZED_ID ||
        item.category_ids.includes(UNCATEGORIZED_ID),
    ).length,
    last_synced_at: syncedTimes[0] ?? null,
  };
}

export async function mockFetchConversations(signal?: AbortSignal): Promise<ConversationListData> {
  await delay(110, signal);
  const items = CONVERSATIONS.slice().sort((a, b) => {
    const left = a.last_message_at ? Date.parse(a.last_message_at) : 0;
    const right = b.last_message_at ? Date.parse(b.last_message_at) : 0;
    return right - left || b.id - a.id;
  });
  return {
    items,
    page: { page_size: 50, next_cursor: null, has_more: false, total: items.length },
    summary: {
      total: items.length,
      sync_failed: items.filter((item) => item.sync_state === 'failed').length,
      sync_partial: items.filter((item) => item.sync_state === 'partial').length,
      syncing: items.filter((item) => item.sync_state === 'syncing').length,
      processing: items.filter((item) => item.split_state === 'queued' || item.split_state === 'running').length,
      pending: items.filter((item) => item.sync_state === 'pending').length,
    },
  };
}
