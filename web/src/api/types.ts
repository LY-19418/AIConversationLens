/**
 * 与 docs/03 v1.3.4 第 4 章对齐的前端类型镜像。
 * 只抄契约字段，不在此处增删或重命名字段；后端就绪后无需改组件。
 */

export interface ApiEnvelope<T> {
  code: number;
  message: string;
  data: T;
  request_id: string;
  details?: ApiErrorDetail[];
}

export interface ApiErrorDetail {
  field: string;
  reason: string;
}

export interface PageInfo {
  page_size: number;
  next_cursor: string | null;
  has_more: boolean;
  /** 仅第一页返回，避免每次 count。 */
  total?: number;
}

export interface Paginated<T> {
  items: T[];
  page: PageInfo;
}

/** 03 2.12：对外统一使用 display_status。 */
export type DisplayStatus = 'processing' | 'ready' | 'needs_retry' | 'incomplete';

/** 03 2.4.4：missing = 片段内没有 assistant 消息。 */
export type AnswerStatus = 'complete' | 'incomplete' | 'missing';

export type PlatformCode = 'deepseek' | 'doubao' | 'kimi';

export type TitleSource = 'ai' | 'fallback' | 'manual';

export type CategorySource = 'auto' | 'manual';

export type SyncState = 'pending' | 'syncing' | 'synced' | 'partial' | 'failed';

export type SplitState = 'none' | 'queued' | 'running' | 'done' | 'failed';

export type QuestionSort = 'last_discussed_at' | 'created_at';

export interface PrimaryCategory {
  id: number;
  name: string;
  path: string;
}

/** A-08 GET /questions 列表项。 */
export interface QuestionListItem {
  id: number;
  title: string;
  summary: string | null;
  display_status: DisplayStatus;
  primary_category: PrimaryCategory | null;
  category_ids: number[];
  keywords: string[];
  occurrence_count: number;
  merged_occurrence_count: number;
  source_platforms: PlatformCode[];
  last_discussed_at: string | null;
  title_is_manual: boolean;
  category_is_manual: boolean;
  created_at: string;
}

export interface QuestionListQuery {
  category_id?: number;
  include_children?: boolean;
  uncategorized?: boolean;
  q?: string;
  display_status?: DisplayStatus;
  conversation_id?: number;
  sort?: QuestionSort;
  cursor?: string;
  page_size?: number;
}

/** A-08 data.summary：按当前筛选统计，与 items 同级，不随分页变化。 */
export interface QuestionSummary {
  total: number;
  processing: number;
  ready: number;
  needs_retry: number;
  incomplete: number;
}

export interface QuestionListData extends Paginated<QuestionListItem> {
  summary?: QuestionSummary;
}

/** A-09 GET /questions/{id} 分类项。 */
export interface QuestionCategory {
  id: number;
  name: string;
  path: string;
  level: number;
  is_primary: boolean;
  source: CategorySource;
}

/** A-09 GET /questions/{id} 片段项（一条讨论记录）。 */
export interface QuestionOccurrence {
  id: number;
  conversation_id: number;
  conversation_title: string;
  conversation_url: string;
  platform: PlatformCode;
  start_seq_no: number;
  end_seq_no: number;
  question_content: string;
  answer_preview: string;
  answer_preview_char_count: number;
  answer_preview_truncated: boolean;
  answer_status: AnswerStatus;
  content_changed_at: string | null;
  merged_at: string | null;
  merge_score: number | null;
  can_detach: boolean;
  discussed_at: string;
}

/** A-09 GET /questions/{id}。 */
export interface QuestionDetail {
  id: number;
  title: string;
  title_source: TitleSource;
  summary: string | null;
  keywords: string[];
  display_status: DisplayStatus;
  categories: QuestionCategory[];
  occurrence_count: number;
  merged_occurrence_count: number;
  first_discussed_at: string | null;
  last_discussed_at: string | null;
  occurrences: QuestionOccurrence[];
  occurrences_has_more?: boolean;
  created_at: string;
  updated_at: string;
}

/** A-13 GET /categories 节点。 */
export interface CategoryNode {
  id: number;
  name: string;
  parent_id: number;
  level: number;
  path: string;
  sort_order?: number;
  is_system: boolean;
  source: 'seed' | 'auto' | 'manual';
  question_count: number;
  question_count_with_children: number;
  delete_impact?: {
    subtree_count: number;
    affected_question_count: number;
  };
  children: CategoryNode[];
}

export interface CategoryTreeData {
  tree: CategoryNode[];
  uncategorized_id: number;
}

/** A-04 GET /conversations 列表项。 */
export interface ConversationListItem {
  id: number;
  platform: PlatformCode;
  title: string;
  url: string;
  message_count: number;
  question_count: number;
  last_message_at: string | null;
  last_synced_at: string | null;
  sync_state: SyncState;
  sync_error_code: string | null;
  split_state: SplitState;
  is_platform_deleted: boolean;
  created_at: string;
}

/** A-04 data.summary：按筛选条件统计，与 items 同级。 */
export interface ConversationSummary {
  total: number;
  sync_failed: number;
  sync_partial: number;
  syncing: number;
  processing: number;
  pending: number;
}

export interface ConversationListData extends Paginated<ConversationListItem> {
  summary: ConversationSummary;
}

/** A-02 GET /health/ready。 */
export interface HealthReadyData {
  status: 'ready' | 'degraded' | 'not_ready';
  db: string;
  migration: string;
  ai_configured: boolean;
  worker: string;
}

/* ---------- A-10 PATCH /questions/{id} ---------- */

export interface QuestionPatchRequest {
  title?: string;
  category_ids?: number[];
  expected_updated_at?: string;
}

/** A-10 data：A-09 的精简版。 */
export interface QuestionPatchData {
  id: number;
  title: string;
  title_source: TitleSource;
  categories: QuestionCategory[];
  category_source: CategorySource;
  updated_at: string;
}

/* ---------- A-12 POST /questions/{id}/resplit ---------- */

export interface ResplitRequest {
  force?: boolean;
}

/** A-12 data.job 精简任务对象。 */
export interface ResplitJobRef {
  id: number;
  conversation_id: number;
  job_type: 'resplit';
  status: 'queued' | 'running';
  from_seq_no: number;
  to_seq_no: number;
  attempt: number;
  max_attempts: number;
  created_at: string;
}

export interface ResplitData {
  idempotent: boolean;
  job: ResplitJobRef;
  removed_questions: number;
  kept_questions: number;
}

/* ---------- A-17 / A-18 / A-19 任务 ---------- */

export type JobStatus =
  | 'queued'
  | 'running'
  | 'succeeded'
  | 'partial'
  | 'failed'
  | 'skipped'
  | 'canceled';

export type JobType = 'split' | 'resplit';

/** A-17 job.stats：结构随阶段变化，按 JSON 对象原样展示。 */
export type JobStats = Record<string, unknown>;

/** A-17 GET /jobs/{id}；A-18 items[] 与 A-19 data.job 复用同一结构。 */
export interface JobDetail {
  id: number;
  conversation_id: number;
  job_type: JobType | string;
  status: JobStatus;
  attempt: number;
  max_attempts: number;
  from_seq_no: number;
  to_seq_no: number;
  error_code: string | null;
  error_message: string | null;
  provider: string | null;
  model: string | null;
  prompt_version: string | null;
  skill_version: string | null;
  stats: JobStats | null;
  created_at: string;
  started_at: string | null;
  finished_at: string | null;
  duration_ms: number | null;
  can_retry: boolean;
}

/** A-18 GET /jobs 查询参数（status 可重复）。 */
export interface JobListQuery {
  conversation_id?: number;
  status?: JobStatus[];
  cursor?: string;
  page_size?: number;
}

export type JobListData = Paginated<JobDetail>;

/** A-19 POST /jobs/{id}/retry。 */
export interface JobRetryData {
  idempotent: boolean;
  job: JobDetail;
}

/* ---------- A-20 GET /overview ---------- */

export interface OverviewData {
  conversation_count: number;
  question_count: number;
  processing_count: number;
  needs_retry_count: number;
  sync_pending_count: number;
  sync_syncing_count: number;
  sync_failed_count: number;
  sync_partial_count: number;
  incomplete_count: number;
  uncategorized_count: number;
  last_synced_at: string | null;
}

/* ---------- A-22 detach / A-23 relink ---------- */

export interface DetachRequest {
  title?: string;
  category_ids?: number[];
}

export interface DetachInherited {
  title: boolean;
  summary: boolean;
  categories: number;
}

export interface DetachData {
  new_question_id: number;
  occurrence_id: number;
  from_question_id: number;
  already_detached: boolean;
  inherited: DetachInherited;
  from_question_occurrence_count: number;
  /** 防御分支：仅当原问题被移空时出现。 */
  from_question_deleted?: boolean;
}

export interface RelinkRequest {
  target_question_id: number;
}

export interface RelinkData {
  occurrence_id: number;
  from_question_id: number;
  to_question_id: number;
  already_linked: boolean;
  source_question_deleted: boolean;
  target_occurrence_count: number;
}
