/**
 * Mock 分页与契约字段校验（不进入运行时构建）。
 * 运行：node_modules/.bin/esbuild scripts/verify-mock-pagination.mjs --bundle --platform=node --format=esm --outfile=<临时文件> && node <临时文件>
 */
import {
  mockFetchCategories,
  mockFetchQuestionDetail,
  mockFetchQuestions,
} from '../src/mocks/api.ts';

const PAGE_SIZE = 50;
const failures = [];

function assert(condition, label) {
  if (!condition) failures.push(label);
}

async function walk(params) {
  const ids = [];
  let cursor;
  let pages = 0;
  let total;
  for (;;) {
    const response = await mockFetchQuestions({ ...params, page_size: PAGE_SIZE, cursor });
    pages += 1;
    if (pages === 1) {
      total = response.page.total;
      assert(response.summary?.total === total, 'summary.total must equal page.total');
      const sum =
        response.summary.processing +
        response.summary.ready +
        response.summary.needs_retry +
        response.summary.incomplete;
      assert(sum === total, `summary breakdown ${sum} != total ${total}`);
    }
    ids.push(...response.items.map((item) => item.id));
    cursor = response.page.next_cursor ?? undefined;
    if (!response.page.has_more) break;
    if (pages > 30) throw new Error('pagination did not terminate');
  }
  return { ids, pages, total };
}

const cases = [
  { label: 'all', params: { include_children: true } },
  { label: 'category 1 (with children)', params: { category_id: 1, include_children: true } },
  { label: 'category 10 (Go)', params: { category_id: 10, include_children: true } },
  { label: 'category 11 (Gin)', params: { category_id: 11, include_children: true } },
  { label: 'category 1 (direct only)', params: { category_id: 1, include_children: false } },
  { label: 'uncategorized', params: { uncategorized: true } },
  { label: 'status needs_retry', params: { display_status: 'needs_retry' } },
  { label: 'status processing', params: { display_status: 'processing' } },
  { label: 'keyword gin', params: { q: 'gin' } },
  { label: 'keyword 索引', params: { q: '索引' } },
  { label: 'sort created_at', params: { sort: 'created_at' } },
];

const results = [];
for (const testCase of cases) {
  const { ids, pages, total } = await walk(testCase.params);
  const unique = new Set(ids);
  assert(unique.size === ids.length, `${testCase.label}: duplicate ids`);
  assert(ids.length === total, `${testCase.label}: count ${ids.length} != total ${total}`);
  assert(pages === Math.max(1, Math.ceil(total / PAGE_SIZE)), `${testCase.label}: page count ${pages}`);
  results.push({ label: testCase.label, total, pages, duplicates: ids.length - unique.size });
}

const tree = await mockFetchCategories();
assert(tree.uncategorized_id === 9, 'uncategorized_id must be 9');
const systemIndex = tree.tree.findIndex((node) => node.id === tree.uncategorized_id);
assert(systemIndex === tree.tree.length - 1, 'uncategorized must be the last root node');
const allRoots = tree.tree.filter((node) => node.id !== 9);
const allCount = allRoots.reduce((sum, node) => sum + node.question_count_with_children, 0) +
  (tree.tree[systemIndex]?.question_count_with_children ?? 0);
const allQuestions = await mockFetchQuestions({ page_size: 100 });
assert(allCount === allQuestions.page.total, `tree total ${allCount} != questions ${allQuestions.page.total}`);

const detail = await mockFetchQuestionDetail(9001);
assert(detail.occurrences.length === detail.occurrence_count, 'occurrence_count mismatch');
assert(detail.occurrences[0].discussed_at >= detail.occurrences[1].discussed_at, 'occurrences must be DESC');
assert(detail.occurrences[0].answer_preview_char_count > 600, 'sample answer should exceed fold threshold');
assert(detail.occurrences[0].answer_preview_truncated === true, 'sample answer truncated flag');
assert(detail.occurrences[1].merged_at !== null, 'merged occurrence flag');
assert(detail.occurrences[1].can_detach === true, 'merged occurrence can_detach');

const doubao = await mockFetchQuestionDetail(9005);
assert(
  doubao.occurrences.some((item) => item.platform === 'doubao'),
  'constructed cross-platform occurrence should exist',
);

let invalidCursorCode = null;
try {
  await mockFetchQuestions({ cursor: 'not-a-cursor', page_size: 50 });
} catch (error) {
  invalidCursorCode = error.code;
}
assert(invalidCursorCode === 10005, `invalid cursor should be 10005, got ${invalidCursorCode}`);

console.log(JSON.stringify({ results, treeTotal: allCount, failures }, null, 2));
if (failures.length > 0) process.exitCode = 1;
