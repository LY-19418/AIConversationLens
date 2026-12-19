/**
 * W3-01 Mock API 流程验证（开发工具，不参与构建）。
 * 运行：node_modules/.bin/esbuild scripts/verify-w301-mock.mjs --bundle --platform=node --format=esm --outfile=<临时文件> && node <临时文件>
 */
import {
  mockDetachOccurrence,
  mockFetchCategories,
  mockFetchJob,
  mockFetchJobs,
  mockFetchOverview,
  mockFetchQuestionDetail,
  mockFetchQuestions,
  mockPatchQuestion,
  mockRelinkOccurrence,
  mockResplitQuestion,
  mockRetryJob,
} from '../src/mocks/api.ts';
import { describeApiError } from '../src/api/errors.ts';
import { ApiError } from '../src/api/client.ts';

const failures = [];
function assert(condition, label) {
  if (!condition) failures.push(label);
}
async function expectCode(promise, code, label) {
  try {
    await promise;
    failures.push(`${label}: expected ${code}, resolved`);
  } catch (error) {
    assert(error instanceof ApiError && error.code === code, `${label}: expected ${code}, got ${error?.code}`);
  }
}

// A-20 概览初始值
const overview0 = await mockFetchOverview();
assert(overview0.conversation_count === 8, 'overview conversation_count');
assert(overview0.question_count === 60, `overview question_count ${overview0.question_count}`);
assert(overview0.processing_count === 2, `overview processing_count ${overview0.processing_count}`);
assert(
  overview0.sync_pending_count + overview0.sync_syncing_count + overview0.sync_failed_count + overview0.sync_partial_count <=
    overview0.conversation_count,
  'sync counts mutually exclusive',
);
assert(overview0.last_synced_at !== null, 'last_synced_at present');

// A-10 标题与分类
const patched = await mockPatchQuestion(9002, { title: '  人工改的 Gin 路由标题  ' });
assert(patched.title === '人工改的 Gin 路由标题', 'patch title trimmed');
assert(patched.title_source === 'manual', 'patch title manual');
assert(patched.category_source === 'auto', 'category source stays auto');
const d2 = await mockFetchQuestionDetail(9002);
assert(d2.title === '人工改的 Gin 路由标题' && d2.title_source === 'manual', 'detail reflects title');
const catPatched = await mockPatchQuestion(9002, { category_ids: [11, 14] });
assert(catPatched.categories.length === 2 && catPatched.categories[0].id === 11, 'category order');
assert(catPatched.categories[0].is_primary && catPatched.categories[1].is_primary === false, 'primary category');
assert(catPatched.category_source === 'manual', 'category_source manual');
const cleared = await mockPatchQuestion(9002, { category_ids: [] });
assert(cleared.categories.length === 1 && cleared.categories[0].id === 9, 'clear -> uncategorized');
await expectCode(mockPatchQuestion(9002, { category_ids: [1, 2, 3] }), 30005, 'patch >2 categories');
await expectCode(mockPatchQuestion(9002, { category_ids: [9999] }), 30001, 'patch unknown category');
await expectCode(
  mockPatchQuestion(9002, { title: '旧版本', expected_updated_at: '2000-01-01T00:00:00.000Z' }),
  30002,
  'patch optimistic lock',
);
await expectCode(mockPatchQuestion(9002, {}), 10001, 'patch empty body');
await expectCode(mockPatchQuestion(999999, { title: 'x' }), 30001, 'patch missing question');
await expectCode(mockPatchQuestion(9002, { title: '一'.repeat(41) }), 10001, 'patch title too long');
await expectCode(mockPatchQuestion(9002, { title: '12345' }), 10001, 'patch pure digits');
const listAfter = await mockFetchQuestions({ q: '人工改的 Gin 路由标题' });
assert(listAfter.items[0]?.id === 9002 && listAfter.items[0]?.title_is_manual === true, 'list reflects patched title');

// A-18 任务列表过滤 / 排序 / 游标
const jobsAll = await mockFetchJobs({ page_size: 100 });
assert(jobsAll.items.length === 8 && jobsAll.page.total === 8 && jobsAll.page.has_more === false, 'jobs all');
for (let i = 1; i < jobsAll.items.length; i += 1) {
  const prev = jobsAll.items[i - 1];
  const cur = jobsAll.items[i];
  assert(
    Date.parse(prev.created_at) > Date.parse(cur.created_at) ||
      (Date.parse(prev.created_at) === Date.parse(cur.created_at) && prev.id > cur.id),
    'jobs sorted created_at DESC, id DESC',
  );
}
const jobsFailed = await mockFetchJobs({ status: ['failed', 'partial'], page_size: 100 });
assert(
  jobsFailed.items.length === 2 && jobsFailed.items.every((j) => ['failed', 'partial'].includes(j.status)),
  'jobs status filter',
);
const jobsConv = await mockFetchJobs({ conversation_id: 7001, page_size: 100 });
assert(jobsConv.items.length === 2 && jobsConv.items.every((j) => j.conversation_id === 7001), 'jobs conversation filter');
const seen = [];
let cursor;
for (;;) {
  const page = await mockFetchJobs({ page_size: 3, cursor });
  seen.push(...page.items.map((j) => j.id));
  if (!page.page.has_more) break;
  cursor = page.page.next_cursor ?? undefined;
  if (!cursor) break;
}
assert(seen.length === 8 && new Set(seen).size === 8, `jobs cursor pages no dup/miss: ${seen.join(',')}`);
assert((await mockFetchJobs({ page_size: 3 })).page.total === 8, 'first page total');
assert((await mockFetchJobs({ page_size: 3, cursor })).page.total === undefined, 'later page no total');
await expectCode(mockFetchJobs({ cursor: 'bad-cursor' }), 10005, 'jobs bad cursor');
await expectCode(mockFetchJobs({ status: ['nonsense'] }), 10001, 'jobs bad status');
await expectCode(mockFetchJobs({ page_size: 0 }), 10005, 'jobs bad page_size');

// A-17 / A-19
const job104 = await mockFetchJob(104);
assert(job104.status === 'failed' && job104.can_retry === true && job104.error_code === '40004', 'job 104 failed can_retry');
assert('can_retry' in job104 && 'stats' in job104 && 'duration_ms' in job104, 'job A-17 fields');
await expectCode(mockFetchJob(99999), 30012, 'job detail 30012');
await expectCode(mockRetryJob(101), 30013, 'retry succeeded -> 30013');
await expectCode(mockRetryJob(107), 30013, 'retry skipped -> 30013');
await expectCode(mockRetryJob(99999), 30012, 'retry missing -> 30012');
const retry1 = await mockRetryJob(104);
assert(retry1.idempotent === false && retry1.job.status === 'queued' && retry1.job.attempt === 0, 'retry first queued');
assert(retry1.job.error_code === null && retry1.job.error_message === null && retry1.job.can_retry === false, 'retry clears error');
const retry2 = await mockRetryJob(104);
assert(retry2.idempotent === true && retry2.job.id === 104, 'retry repeat idempotent');
const retryRunning = await mockRetryJob(103);
assert(retryRunning.idempotent === true && retryRunning.job.status === 'running', 'retry running idempotent');

// A-12 resplit：幂等、人工值保留、30013 文案分流
await mockPatchQuestion(9002, { title: '人工保留问题' });
const resplit1 = await mockResplitQuestion(9002, {});
assert(resplit1.idempotent === false && resplit1.job.job_type === 'resplit' && resplit1.job.status === 'queued', 'resplit queued');
assert(
  resplit1.kept_questions === 1 && resplit1.removed_questions === 0,
  `resplit manual kept ${resplit1.kept_questions}/${resplit1.removed_questions}`,
);
assert(resplit1.job.from_seq_no === 0 && resplit1.job.attempt === 0 && resplit1.job.max_attempts === 3, 'resplit job fields');
const resplit2 = await mockResplitQuestion(9002, {});
assert(
  resplit2.idempotent === true &&
    resplit2.job.id === resplit1.job.id &&
    resplit2.removed_questions === 0 &&
    resplit2.kept_questions === 0,
  'resplit idempotent',
);
const resplit3 = await mockResplitQuestion(9005, {});
assert(resplit3.idempotent === false && resplit3.removed_questions === 1 && resplit3.kept_questions === 0, 'resplit removes non-manual');
await expectCode(mockFetchQuestionDetail(9005), 30001, 'resplit removed question until mock worker restores');
await expectCode(mockResplitQuestion(99999, {}), 30001, 'resplit missing question');
const resplitMsg = describeApiError(new ApiError(30013, '任务当前不可重试'), 'resplit');
const retryMsg = describeApiError(new ApiError(30013, '任务当前不可重试'), 'retry');
assert(resplitMsg.includes('没有可整理的消息') && retryMsg.includes('不可重试'), '30013 split by surface');
assert(describeApiError(new ApiError(30013, '任务当前不可重试')) === '任务当前不可重试', 'generic 30013 message kept');
const detachMsgs = [30016, 30017, 30001].map((code) => describeApiError(new ApiError(code, ''), 'detach'));
assert(
  detachMsgs[0].includes('不属于当前问题') && detachMsgs[1].includes('不能移出') && detachMsgs[2].includes('不存在'),
  'detach 30016/30017/30001 messages',
);
assert(/原问题已不存在/.test(describeApiError(new ApiError(30019, ''), 'relink')), 'relink 30019 message');
assert(/任务不存在/.test(describeApiError(new ApiError(30012, ''), 'retry')), 'retry 30012 message');
assert(/没有可整理的消息/.test(describeApiError(new ApiError(30013, ''), 'resplit')), 'resplit 30013 message');

// A-22 / A-23：移出 → 撤销 → 再移出
const before = await mockFetchQuestionDetail(9001);
const merged = before.occurrences.find((o) => o.merged_at && o.can_detach);
assert(Boolean(merged), '9001 has detachable merged occurrence');
const detached = await mockDetachOccurrence(9001, merged.id, {});
assert(detached.already_detached === false && detached.from_question_occurrence_count === 1, 'detach count');
assert(detached.inherited.title && detached.inherited.summary && detached.inherited.categories === 1, 'detach inherits');
const fromAfter = await mockFetchQuestionDetail(9001);
assert(fromAfter.occurrence_count === 1 && fromAfter.occurrences.length === 1, 'source decremented');
const newDetail = await mockFetchQuestionDetail(detached.new_question_id);
assert(newDetail.title === before.title && newDetail.summary === before.summary, 'new question inherits title/summary');
assert(newDetail.occurrences[0].merged_at === null && newDetail.occurrence_count === 1, 'new occurrence reset');
const detachAgain = await mockDetachOccurrence(9001, merged.id, {});
assert(detachAgain.already_detached === true && detachAgain.new_question_id === detached.new_question_id, 'detach idempotent');
await expectCode(mockDetachOccurrence(9002, merged.id, {}), 30016, 'detach wrong question -> 30016');
const firstOcc = fromAfter.occurrences[0];
await expectCode(mockDetachOccurrence(9001, firstOcc.id, {}), 30017, 'detach unmerged -> 30017');
const relinked = await mockRelinkOccurrence(detached.new_question_id, merged.id, 9001);
assert(relinked.already_linked === false && relinked.source_question_deleted === true, 'undo relink deletes empty source');
assert(relinked.target_occurrence_count === 2, `undo target count ${relinked.target_occurrence_count}`);
await expectCode(mockFetchQuestionDetail(detached.new_question_id), 30001, 'new question removed after undo');
const back = await mockFetchQuestionDetail(9001);
const backOcc = back.occurrences.find((o) => o.id === merged.id);
assert(
  backOcc && backOcc.merged_at !== null && backOcc.merge_score === null && backOcc.can_detach === true,
  'relinked occurrence merged_at now/score null/can_detach',
);
// 对已删除的源问题再次调用：按 A-23 步骤 5 返回 30019（即使片段已在原目标）
await expectCode(
  mockRelinkOccurrence(detached.new_question_id, merged.id, 9001),
  30019,
  'relink from deleted source -> 30019',
);
const detachSecond = await mockDetachOccurrence(9001, merged.id, { title: '自定义标题', category_ids: [12] });
assert(
  detachSecond.already_detached === false && detachSecond.inherited.title === false && detachSecond.inherited.categories === 0,
  'second detach with overrides',
);
const customDetail = await mockFetchQuestionDetail(detachSecond.new_question_id);
assert(customDetail.title === '自定义标题' && customDetail.categories[0].id === 12, 'detach title/category overrides');
// 源问题 9001 仍在，片段已在目标 10002：幂等命中 already_linked=true
const relinkAgain = await mockRelinkOccurrence(9001, merged.id, detachSecond.new_question_id);
assert(relinkAgain.already_linked === true && relinkAgain.source_question_deleted === false, 'relink idempotent');
await expectCode(mockRelinkOccurrence(9002, merged.id, 9001), 30016, 'relink not owned by source -> 30016');
await expectCode(mockRelinkOccurrence(detachSecond.new_question_id, merged.id, 999999), 30001, 'relink missing target -> 30001');
const d3 = await mockDetachOccurrence(9001, merged.id, {});
assert(d3.already_detached === true && d3.new_question_id === detachSecond.new_question_id, 'detach third time idempotent');
const originalNow = await mockFetchQuestionDetail(9001);
await mockRelinkOccurrence(originalNow.id, originalNow.occurrences[0].id, d3.new_question_id);
await expectCode(mockRelinkOccurrence(d3.new_question_id, merged.id, 9001), 30019, 'relink deleted original -> 30019');

const tree = await mockFetchCategories();
assert(tree.tree.length > 0 && tree.uncategorized_id === 9, 'categories tree still valid');

console.log(JSON.stringify({ failures, jobsTotalInitial: jobsAll.page.total, checkedAt: new Date().toISOString() }, null, 2));
if (failures.length > 0) process.exitCode = 1;
