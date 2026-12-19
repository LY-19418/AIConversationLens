/**
 * W3-01 浏览器验证（Chrome headless + CDP，开发工具，不参与构建）。
 *   node scripts/verify-w301-ui.mjs real [http://127.0.0.1:5173]
 *   node scripts/verify-w301-ui.mjs mock [http://127.0.0.1:5174]
 * real 模式只读验证（不提交任何写请求）；mock 模式跑编辑/纠错/任务全流程。
 */
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const CHROME = 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const MODE = process.argv[2] ?? 'real';
const BASE = (process.argv[3] ?? (MODE === 'mock' ? 'http://127.0.0.1:5174' : 'http://127.0.0.1:5173')).replace(/\/+$/, '');
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function connect(wsUrl) {
  const socket = new WebSocket(wsUrl);
  const pending = new Map();
  const listeners = new Map();
  let sequence = 0;
  const opened = new Promise((resolve, reject) => {
    socket.addEventListener('open', resolve, { once: true });
    socket.addEventListener('error', reject, { once: true });
  });
  socket.addEventListener('message', (event) => {
    const message = JSON.parse(event.data);
    if (!message.id) {
      const handlers = listeners.get(message.method);
      if (handlers) for (const handler of handlers) handler(message.params);
      return;
    }
    const entry = pending.get(message.id);
    if (!entry) return;
    pending.delete(message.id);
    if (message.error) entry.reject(new Error(message.error.message));
    else entry.resolve(message.result);
  });
  return {
    async send(method, params = {}) {
      await opened;
      const id = ++sequence;
      socket.send(JSON.stringify({ id, method, params }));
      return new Promise((resolve, reject) => pending.set(id, { resolve, reject }));
    },
    on(method, handler) {
      const handlers = listeners.get(method) ?? [];
      handlers.push(handler);
      listeners.set(method, handlers);
    },
    close() {
      socket.close();
    },
  };
}

async function launch(port, errors) {
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'lens-w301-'));
  const child = spawn(
    CHROME,
    [
      '--headless=new',
      '--disable-gpu',
      '--hide-scrollbars',
      '--no-first-run',
      '--no-default-browser-check',
      '--window-size=1500,950',
      `--remote-debugging-port=${port}`,
      `--user-data-dir=${profile}`,
      'about:blank',
    ],
    { stdio: 'ignore' },
  );
  for (let i = 0; i < 80; i += 1) {
    try {
      const targets = await fetch(`http://127.0.0.1:${port}/json/list`).then((res) => res.json());
      const page = targets.find((target) => target.type === 'page');
      if (page?.webSocketDebuggerUrl) {
        const cdp = connect(page.webSocketDebuggerUrl);
        await cdp.send('Page.enable');
        await cdp.send('Runtime.enable');
        cdp.on('Runtime.exceptionThrown', (params) => {
          errors.push(params.exceptionDetails?.exception?.description ?? params.exceptionDetails?.text ?? 'exception');
        });
        cdp.on('Runtime.consoleAPICalled', (params) => {
          if (params.type === 'error') {
            errors.push(params.args?.map((arg) => arg.value ?? arg.description ?? '').join(' ').slice(0, 300));
          }
        });
        return { cdp, child };
      }
    } catch {
      // Chrome 还没起来
    }
    await sleep(200);
  }
  throw new Error('Chrome CDP not ready');
}

async function evaluate(cdp, expression) {
  const result = await cdp.send('Runtime.evaluate', {
    expression,
    returnByValue: true,
    awaitPromise: true,
  });
  if (result.exceptionDetails) {
    throw new Error(result.exceptionDetails.exception?.description ?? result.exceptionDetails.text);
  }
  return result.result.value;
}

async function navigate(cdp, url) {
  await cdp.send('Page.navigate', { url });
  for (let i = 0; i < 100; i += 1) {
    const ready = await evaluate(cdp, 'document.readyState');
    if (ready === 'complete') {
      await sleep(600);
      return;
    }
    await sleep(100);
  }
}

async function waitFor(cdp, expression, label, timeoutMs = 15000) {
  const started = Date.now();
  let lastError = null;
  while (Date.now() - started < timeoutMs) {
    try {
      if (await evaluate(cdp, `Boolean(${expression})`)) return;
    } catch (error) {
      lastError = error;
    }
    await sleep(150);
  }
  throw new Error(`waitFor timeout: ${label}${lastError ? ` (${lastError.message})` : ''}`);
}

async function setViewport(cdp, width, height = 900) {
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
  });
}

const report = { mode: MODE, base: BASE, failures: [], passed: [], details: {}, consoleErrors: [] };

function check(condition, label, detail) {
  if (condition) report.passed.push(label);
  else report.failures.push(detail ? `${label}: ${detail}` : label);
}

async function clickExpr(cdp, expr) {
  return evaluate(cdp, `(() => { const el = ${expr}; if (!el) return false; el.click(); return true; })()`);
}

async function setInput(cdp, selector, value) {
  return evaluate(
    cdp,
    `(() => { const el = document.querySelector(${JSON.stringify(selector)}); if (!el) return false; const setter = Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, 'value').set; setter.call(el, ${JSON.stringify(value)}); el.dispatchEvent(new Event('input', { bubbles: true })); return true; })()`,
  );
}

const TOKEN_HEADER = "headers: { Authorization: 'Bearer ' + localStorage.getItem('lens.token') }";

async function runReal(cdp) {
  await setViewport(cdp, 1440, 900);
  await navigate(cdp, `${BASE}/settings`);
  await evaluate(cdp, "localStorage.setItem('lens.token','dev-token'); localStorage.removeItem('lens.api_base'); true");
  await navigate(cdp, `${BASE}/`);
  await waitFor(
    cdp,
    "document.querySelector('[data-testid=\"overview-bar\"]')?.dataset.processing !== ''",
    'overview loaded',
    15000,
  );
  await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", 'question rows loaded', 15000);

  const domOverview = await evaluate(
    cdp,
    `(() => {
      const t = (id) => document.querySelector('[data-testid="' + id + '"]')?.textContent ?? null;
      return {
        conversations: t('overview-conversations'), questions: t('overview-questions'),
        processing: t('overview-processing'), needsRetry: t('overview-needs-retry'),
        uncategorized: t('overview-uncategorized'), incomplete: t('overview-incomplete'),
        syncFailed: t('overview-sync-failed'), syncPartial: t('overview-sync-partial'),
        syncPending: t('overview-sync-pending'), syncSyncing: t('overview-sync-syncing'),
      };
    })()`,
  );
  const apiOverview = await evaluate(
    cdp,
    `(async () => { const r = await fetch('/api/v1/overview', { ${TOKEN_HEADER} }); const j = await r.json(); return j.data; })()`,
  );
  const pairs = [
    ['conversations', 'conversation_count'],
    ['questions', 'question_count'],
    ['processing', 'processing_count'],
    ['needsRetry', 'needs_retry_count'],
    ['uncategorized', 'uncategorized_count'],
    ['incomplete', 'incomplete_count'],
    ['syncFailed', 'sync_failed_count'],
    ['syncPartial', 'sync_partial_count'],
    ['syncPending', 'sync_pending_count'],
    ['syncSyncing', 'sync_syncing_count'],
  ];
  let overviewMatches = true;
  for (const [domKey, apiKey] of pairs) {
    if (Number(domOverview[domKey]) !== apiOverview[apiKey]) overviewMatches = false;
  }
  check(overviewMatches, 'overview counts equal A-20 API', JSON.stringify({ domOverview, apiOverview }));
  report.details.apiOverview = apiOverview;

  const questionRowCount = await evaluate(cdp, "document.querySelectorAll('.question-row').length");
  check(questionRowCount > 0 && Number(domOverview.questions) > questionRowCount, 'real list paged, overview from API', `rows=${questionRowCount}`);

  // 三档三栏布局
  for (const width of [1440, 1280, 1024]) {
    await setViewport(cdp, width, 900);
    await sleep(300);
    const widths = await evaluate(
      cdp,
      `(() => {
        const q = (s) => Math.round(document.querySelector(s).getBoundingClientRect().width);
        return { category: q('.col-category'), list: q('.col-list'), preview: q('.col-preview'), scrollW: document.documentElement.scrollWidth, innerW: window.innerWidth, overviewVisible: Boolean(document.querySelector('.overview-bar')) };
      })()`,
    );
    report.details[`layout${width}`] = widths;
    const expected = width === 1440 ? [248, 360] : width === 1280 ? [232, 336] : [48, 320];
    check(
      Math.abs(widths.category - expected[0]) <= 1 &&
        Math.abs(widths.list - expected[1]) <= 1 &&
        widths.preview > 0 &&
        widths.scrollW <= widths.innerW + 1 &&
        widths.overviewVisible,
      `three-column layout at ${width}`,
      JSON.stringify(widths),
    );
  }
  await setViewport(cdp, 1440, 900);
  await sleep(250);

  // 打开第一个问题
  await clickExpr(cdp, "document.querySelector('.question-row')");
  await waitFor(
    cdp,
    "document.querySelector('.preview .preview-title') && document.querySelectorAll('.occurrence-row').length > 0",
    'preview loaded',
    12000,
  );
  const previewParts = await evaluate(
    cdp,
    `(() => ({
      hasCategoryBtn: Boolean(document.querySelector('[data-testid="open-category-dialog"]')),
      hasResplitBtn: Boolean(document.querySelector('[data-testid="open-resplit-dialog"]')),
      occActions: document.querySelectorAll('.occ-action').length,
    }))()`,
  );
  check(previewParts.hasCategoryBtn && previewParts.hasResplitBtn && previewParts.occActions >= 2, 'preview edit/correct controls rendered');

  // 标题校验：41 rune 禁用保存并提示；40 rune 可保存但不提交（只读）
  await clickExpr(cdp, "document.querySelector('button[aria-label=\"修改标题\"]')");
  await waitFor(cdp, "document.querySelector('input[aria-label=\"问题标题\"]')", 'title editor');
  await setInput(cdp, 'input[aria-label="问题标题"]', '测'.repeat(41));
  await sleep(150);
  const title41 = await evaluate(
    cdp,
    `({ count: document.querySelector('.title-count')?.textContent, error: document.querySelector('#title-editor-error')?.textContent ?? null, disabled: document.querySelector('[data-testid="title-save-btn"]')?.disabled })`,
  );
  check(title41.count === '41/40' && title41.disabled === true && /最多 40/.test(title41.error ?? ''), 'title 41 runes shows count/error and disables save', JSON.stringify(title41));
  await setInput(cdp, 'input[aria-label="问题标题"]', '测'.repeat(40));
  await sleep(150);
  const title40 = await evaluate(
    cdp,
    `({ count: document.querySelector('.title-count')?.textContent, error: Boolean(document.querySelector('#title-editor-error')), disabled: document.querySelector('[data-testid="title-save-btn"]')?.disabled })`,
  );
  check(title40.count === '40/40' && title40.error === false && title40.disabled === false, 'title 40 runes allowed', JSON.stringify(title40));
  await setInput(cdp, 'input[aria-label="问题标题"]', '12345');
  await sleep(150);
  const titleDigits = await evaluate(
    cdp,
    `({ error: document.querySelector('#title-editor-error')?.textContent ?? null, disabled: document.querySelector('[data-testid="title-save-btn"]')?.disabled })`,
  );
  check(/纯数字/.test(titleDigits.error ?? '') && titleDigits.disabled === true, 'title pure digits rejected', JSON.stringify(titleDigits));
  await evaluate(cdp, "document.querySelector('input[aria-label=\"问题标题\"]').dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true })); true");
  await waitFor(cdp, "!document.querySelector('input[aria-label=\"问题标题\"]')", 'title editor cancelled');

  // 分类弹窗（只读打开/关闭）
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-category-dialog\"]')");
  await waitFor(cdp, "document.querySelector('.category-dialog') && document.querySelectorAll('.cat-pick-row').length > 0", 'category dialog');
  const catState = await evaluate(
    cdp,
    `({ title: document.querySelector('.category-dialog .modal-title')?.textContent, subtitle: document.querySelector('.category-dialog .modal-subtitle')?.textContent, options: document.querySelectorAll('.cat-pick-row').length, chips: document.querySelectorAll('.cat-chip').length })`,
  );
  check(catState.title === '修改分类' && /最多选择 2 个/.test(catState.subtitle ?? '') && catState.options > 0, 'category dialog reads A-13 tree', JSON.stringify(catState));
  await clickExpr(cdp, "[...document.querySelectorAll('.category-dialog button')].find((b) => b.textContent.trim() === '取消')");
  await waitFor(cdp, "!document.querySelector('.category-dialog')", 'category dialog closed');

  // 重新拆分确认框（取消，不提交）
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-resplit-dialog\"]')");
  await waitFor(cdp, "document.querySelector('.confirm-dialog')", 'resplit confirm');
  const resplitState = await evaluate(
    cdp,
    `({ title: document.querySelector('.confirm-dialog .modal-title')?.textContent, body: document.querySelector('.confirm-dialog .modal-body')?.textContent ?? '', cancelFocused: document.activeElement?.textContent?.trim() === '取消' })`,
  );
  check(resplitState.title === '重新拆分这个会话？' && resplitState.body.includes('手动改过标题或分类的问题会保留') && resplitState.cancelFocused, 'resplit confirm copy and default focus', JSON.stringify(resplitState));
  await clickExpr(cdp, "[...document.querySelectorAll('.confirm-dialog button')].find((b) => b.textContent.trim() === '取消')");
  await waitFor(cdp, "!document.querySelector('.confirm-dialog')", 'resplit confirm closed');

  // 任务中心：列表、游标翻页、筛选、详情抽屉（不点重试）
  await clickExpr(cdp, "document.querySelector('.nav-item[href=\"/tasks\"]')");
  await waitFor(cdp, "location.pathname === '/tasks' && document.querySelectorAll('.task-row').length > 0", 'tasks page rows', 15000);
  const tasksFirst = await evaluate(
    cdp,
    `({ total: document.querySelector('[data-testid="tasks-total"]')?.dataset.total, rows: document.querySelectorAll('.task-row').length, hasMore: Boolean(document.querySelector('[data-testid="tasks-load-more"]')) })`,
  );
  report.details.tasksFirstPage = tasksFirst;
  check(Number(tasksFirst.total) > tasksFirst.rows && tasksFirst.hasMore, 'tasks A-18 first page and cursor exists', JSON.stringify(tasksFirst));
  await clickExpr(cdp, "document.querySelector('[data-testid=\"tasks-load-more\"]')");
  await waitFor(cdp, `document.querySelectorAll('.task-row').length > ${tasksFirst.rows}`, 'tasks second page', 10000);
  const tasksSecond = await evaluate(
    cdp,
    `(() => { const ids = [...document.querySelectorAll('.task-row')].map((r) => r.dataset.jobId); return { count: ids.length, unique: new Set(ids).size }; })()`,
  );
  check(tasksSecond.count === tasksSecond.unique && tasksSecond.count > tasksFirst.rows, 'tasks cursor page 2 no duplicates', JSON.stringify(tasksSecond));

  await clickExpr(cdp, "document.querySelector('[data-status-filter=\"failed\"]')");
  await waitFor(
    cdp,
    "document.querySelector('[data-status-filter=\"failed\"]')?.getAttribute('aria-pressed') === 'true' && document.querySelectorAll('.task-row').length > 0 && [...document.querySelectorAll('.task-row')].every((r) => r.dataset.jobStatus === 'failed')",
    'failed filter rows',
    10000,
  );
  const failedCount = await evaluate(cdp, "document.querySelectorAll('.task-row').length");
  check(failedCount > 0, 'status filter failed returns only failed jobs', `rows=${failedCount}`);

  await clickExpr(cdp, "document.querySelector('.task-row')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"job-detail-drawer\"]') && document.querySelectorAll('.job-field').length >= 15", 'job drawer loaded', 10000);
  const drawerState = await evaluate(
    cdp,
    `(() => {
      const keys = [...document.querySelectorAll('.job-field')].map((f) => f.dataset.field);
      const canRetry = document.querySelector('.job-field[data-field="can_retry"] dd')?.textContent ?? '';
      const status = document.querySelector('[data-testid="job-detail-drawer"]')?.dataset.jobStatus;
      return { keys, canRetry, status, retryDisabled: document.querySelector('[data-testid="job-retry-btn"]')?.disabled, stats: Boolean(document.querySelector('.job-stats-grid, .job-stats-empty')) };
    })()`,
  );
  const requiredKeys = ['id','conversation_id','job_type','status','attempt','seq','error_code','error_message','provider','model','prompt_version','skill_version','created_at','started_at','finished_at','duration_ms','can_retry'];
  check(
    requiredKeys.every((key) => drawerState.keys.includes(key)) && drawerState.stats && /true/.test(drawerState.canRetry) && drawerState.retryDisabled === false,
    'job drawer shows A-17 fields, can_retry and enabled retry button for failed job',
    JSON.stringify(drawerState),
  );
  await clickExpr(cdp, "document.querySelector('[aria-label=\"关闭任务详情\"]')");
  await waitFor(cdp, "!document.querySelector('[data-testid=\"job-detail-drawer\"]')", 'job drawer closed');

  // 会话 ID 过滤：用接口第一条任务的 conversation_id，对比 UI 与 A-18 total
  const sampleConv = await evaluate(
    cdp,
    `(async () => { const r = await fetch('/api/v1/jobs?page_size=1', { ${TOKEN_HEADER} }); const j = await r.json(); return j.data.items[0].conversation_id; })()`,
  );
  await clickExpr(cdp, "[...document.querySelectorAll('.task-filters button')].find((b) => b.textContent.includes('重置筛选'))");
  await setInput(cdp, '#tasks-conversation-filter', String(sampleConv));
  await waitFor(
    cdp,
    `document.querySelector('[data-testid="tasks-total"]')?.dataset.total !== '' && [...document.querySelectorAll('.task-row')].every((r) => r.textContent.includes('会话 ${sampleConv} ·'))`,
    'conversation filter rows',
    10000,
  );
  const convFilterDom = await evaluate(cdp, "document.querySelector('[data-testid=\"tasks-total\"]')?.dataset.total");
  const convFilterApi = await evaluate(
    cdp,
    `(async () => { const r = await fetch('/api/v1/jobs?conversation_id=${sampleConv}&page_size=100', { ${TOKEN_HEADER} }); const j = await r.json(); return j.data.page.total; })()`,
  );
  check(Number(convFilterDom) === convFilterApi, 'conversation_id filter total equals A-18', `dom=${convFilterDom} api=${convFilterApi}`);

  // 概览条“待重试”跳任务中心（预置 failed + partial 状态筛选）、刷新状态只重读
  await clickExpr(cdp, "document.querySelector('.nav-item[href=\"/\"]')");
  await waitFor(cdp, "location.pathname === '/' && document.querySelector('[data-testid=\"overview-bar\"]')?.dataset.processing !== ''", 'back to workspace', 10000);
  await clickExpr(cdp, "document.querySelector('a.overview-chip[title=\"查看可重试的任务\"]')");
  await waitFor(
    cdp,
    "location.pathname === '/tasks' && document.querySelector('[data-status-filter=\"failed\"]')?.getAttribute('aria-pressed') === 'true' && document.querySelector('[data-status-filter=\"partial\"]')?.getAttribute('aria-pressed') === 'true' && document.querySelectorAll('.task-row').length > 0 && [...document.querySelectorAll('.task-row')].every((r) => ['failed','partial'].includes(r.dataset.jobStatus))",
    'overview chip deep link to tasks filter',
    12000,
  );
  const retryTotalDom = await evaluate(cdp, "document.querySelector('[data-testid=\"tasks-total\"]')?.dataset.total");
  const retryTotalApi = await evaluate(
    cdp,
    `(async () => { const r = await fetch('/api/v1/jobs?status=failed&status=partial&page_size=100', { ${TOKEN_HEADER} }); const j = await r.json(); return j.data.page.total; })()`,
  );
  check(Number(retryTotalDom) === retryTotalApi, 'overview needs_retry deep link total equals A-18', `dom=${retryTotalDom} api=${retryTotalApi}`);

  // 其它页面不回归
  await clickExpr(cdp, "document.querySelector('.nav-item[href=\"/conversations\"]')");
  await waitFor(cdp, "location.pathname === '/conversations' && document.querySelector('.page-conversations')", 'conversations page');
  await clickExpr(cdp, "document.querySelector('.nav-item[href=\"/settings\"]')");
  await waitFor(cdp, "location.pathname === '/settings' && document.querySelector('.page-settings')", 'settings page');
  report.passed.push('conversations/settings pages still load');
}

async function runMock(cdp) {
  await setViewport(cdp, 1440, 900);
  await navigate(cdp, `${BASE}/`);
  await waitFor(
    cdp,
    "document.querySelector('[data-testid=\"overview-bar\"]')?.dataset.processing !== ''",
    'mock overview loaded',
    15000,
  );
  await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", 'mock question rows', 15000);
  const mockOverview = await evaluate(
    cdp,
    `(() => ({ conversations: document.querySelector('[data-testid="overview-conversations"]')?.textContent, questions: document.querySelector('[data-testid="overview-questions"]')?.textContent, processing: document.querySelector('[data-testid="overview-processing"]')?.textContent, needsRetry: document.querySelector('[data-testid="overview-needs-retry"]')?.textContent, uncategorized: document.querySelector('[data-testid="overview-uncategorized"]')?.textContent, incomplete: document.querySelector('[data-testid="overview-incomplete"]')?.textContent }))()`,
  );
  report.details.mockOverview = mockOverview;
  check(
    mockOverview.conversations === '8' && mockOverview.questions === '60' && Number(mockOverview.needsRetry) > 0 && Number(mockOverview.uncategorized) > 0,
    'mock overview values from mock A-20',
    JSON.stringify(mockOverview),
  );

  // 打开 9001（2 个片段，其中 1 个可移出）
  await clickExpr(cdp, "document.querySelector('.question-row[href^=\"/questions/9001\"]')");
  await waitFor(
    cdp,
    "location.pathname === '/questions/9001' && document.querySelector('.preview-title') && document.querySelectorAll('.occurrence-row').length === 2",
    'mock detail 9001',
    12000,
  );
  const initialTitle = await evaluate(cdp, "document.querySelector('.preview-title')?.textContent");

  // 标题：空、纯数字、超限、合法保存
  await clickExpr(cdp, "document.querySelector('button[aria-label=\"修改标题\"]')");
  await waitFor(cdp, "document.querySelector('input[aria-label=\"问题标题\"]')", 'mock title editor');
  await setInput(cdp, 'input[aria-label="问题标题"]', '   ');
  await sleep(80);
  let tstate = await evaluate(cdp, "({ error: document.querySelector('#title-editor-error')?.textContent ?? '', disabled: document.querySelector('[data-testid=\"title-save-btn\"]')?.disabled })");
  check(/不能为空/.test(tstate.error) && tstate.disabled === true, 'mock title empty rejected', JSON.stringify(tstate));
  await setInput(cdp, 'input[aria-label="问题标题"]', '98765');
  await sleep(80);
  tstate = await evaluate(cdp, "({ error: document.querySelector('#title-editor-error')?.textContent ?? '', disabled: document.querySelector('[data-testid=\"title-save-btn\"]')?.disabled })");
  check(/纯数字/.test(tstate.error) && tstate.disabled === true, 'mock title digits rejected', JSON.stringify(tstate));
  await setInput(cdp, 'input[aria-label="问题标题"]', '长'.repeat(41));
  await sleep(80);
  tstate = await evaluate(cdp, "({ count: document.querySelector('.title-count')?.textContent, error: document.querySelector('#title-editor-error')?.textContent ?? '', disabled: document.querySelector('[data-testid=\"title-save-btn\"]')?.disabled })");
  check(tstate.count === '41/40' && /最多 40/.test(tstate.error) && tstate.disabled === true, 'mock title 41 runes rejected', JSON.stringify(tstate));
  const newTitle = 'W3-01 测试标题：Gin 中间件修订';
  await setInput(cdp, 'input[aria-label="问题标题"]', newTitle);
  await sleep(80);
  await clickExpr(cdp, "document.querySelector('[data-testid=\"title-save-btn\"]')");
  await waitFor(
    cdp,
    `document.querySelector('.preview-title')?.textContent === ${JSON.stringify(newTitle)} && Boolean(document.querySelector('.manual-tag')) && !document.querySelector('input[aria-label="问题标题"]')`,
    'mock title saved',
    8000,
  );
  await waitFor(cdp, `document.querySelector('.question-row.is-selected .question-row-title')?.textContent === ${JSON.stringify(newTitle)}`, 'mock list title refreshed', 8000);
  const titleSaved = await evaluate(cdp, "({ note: document.querySelector('.title-saved-note')?.textContent ?? '', title: document.querySelector('.preview-title')?.textContent })");
  check(titleSaved.title === newTitle && /标题已保存/.test(titleSaved.note), 'mock title saved + manual + note + list refreshed', JSON.stringify(titleSaved));

  // 分类：选第二个、第三个禁用、保存、回读、清空归未分类
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-category-dialog\"]')");
  await waitFor(cdp, "document.querySelector('.category-dialog') && document.querySelectorAll('.cat-pick-row').length > 0", 'mock category dialog');
  const initialCat = await evaluate(cdp, "({ chips: [...document.querySelectorAll('.cat-chip-name')].map((e) => e.textContent), options: document.querySelectorAll('.cat-pick-row').length })");
  await clickExpr(cdp, "document.querySelector('.cat-pick-row[data-category-id=\"14\"]')");
  await waitFor(cdp, "document.querySelectorAll('.cat-chip').length === 2", 'mock category selected 2');
  const catTwo = await evaluate(
    cdp,
    `(() => {
      const disabled = [...document.querySelectorAll('.cat-pick-row')].filter((r) => r.disabled);
      const chips = [...document.querySelectorAll('.cat-chip')].map((c) => c.textContent);
      return { disabledCount: disabled.length, disabledTitle: disabled[0]?.title ?? '', chips };
    })()`,
  );
  check(initialCat.options > 10 && catTwo.disabledCount > 0 && catTwo.disabledTitle === '一个问题最多 2 个目录' && catTwo.chips[0].includes('主目录') && catTwo.chips[1].includes('React'), 'mock category max 2 disables rest', JSON.stringify({ initialCat, catTwo }));
  await clickExpr(cdp, "document.querySelector('[data-testid=\"category-save-btn\"]')");
  await waitFor(cdp, "!document.querySelector('.category-dialog')", 'mock category saved dialog closed', 8000);
  await waitFor(cdp, "document.querySelector('[data-testid=\"app-toast\"]')?.textContent?.includes('分类已更新')", 'mock category toast', 5000);
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-category-dialog\"]')");
  await waitFor(cdp, "document.querySelector('.category-dialog') && document.querySelectorAll('.cat-chip').length === 2", 'mock category reopened');
  const reopened = await evaluate(cdp, "[...document.querySelectorAll('.cat-chip-name')].map((e) => e.textContent)");
  check(reopened.includes('Gin') && reopened.includes('React'), 'mock category persisted', JSON.stringify(reopened));
  await clickExpr(cdp, "[...document.querySelectorAll('.category-dialog button')].find((b) => b.textContent.includes('清空，归入未分类'))");
  await waitFor(cdp, "document.querySelectorAll('.cat-chip').length === 0", 'mock category cleared in dialog');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"category-save-btn\"]')");
  await waitFor(cdp, "!document.querySelector('.category-dialog')", 'mock category clear saved', 8000);
  await waitFor(cdp, "document.querySelector('.preview-breadcrumb')?.textContent?.includes('未分类')", 'mock breadcrumb uncategorized', 8000);
  report.passed.push('mock category cleared to uncategorized');

  // 重新拆分：确认框、开始、幂等重复
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-resplit-dialog\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"resplit-dialog-confirm\"]')", 'mock resplit dialog');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"resplit-dialog-confirm\"]')");
  await waitFor(cdp, "!document.querySelector('.confirm-dialog')", 'mock resplit submitted', 8000);
  await waitFor(cdp, "document.querySelector('[data-testid=\"app-toast\"]')?.textContent?.includes('已开始重新整理')", 'mock resplit toast', 5000);
  await clickExpr(cdp, "document.querySelector('[data-testid=\"open-resplit-dialog\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"resplit-dialog-confirm\"]')", 'mock resplit dialog second');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"resplit-dialog-confirm\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"app-toast\"]')?.textContent?.includes('已有整理任务在进行中')", 'mock resplit idempotent toast', 5000);
  report.passed.push('mock resplit confirm + refresh + idempotent repeat');
  // 人工值保留，问题仍在且片段仍为 2
  await waitFor(cdp, "document.querySelector('.preview-title')?.textContent === " + JSON.stringify(newTitle), 'mock manual kept after resplit', 8000);
  const occAfterResplit = await evaluate(cdp, "document.querySelectorAll('.occurrence-row').length");
  check(occAfterResplit === 2, 'mock resplit kept manual question and refreshed detail', `occurrences=${occAfterResplit}`);

  // 移出 → 5 秒撤销条 → 撤销（A-23 指回原问题）
  const detachExpr = "[...document.querySelectorAll('.occ-action')].find((b) => b.dataset.testid && b.dataset.testid.startsWith('detach-btn') && !b.disabled)";
  await clickExpr(cdp, detachExpr);
  await waitFor(cdp, "document.querySelector('.confirm-dialog .modal-title')?.textContent === '移出这条讨论？'", 'mock detach dialog');
  const detachDialogText = await evaluate(cdp, "document.querySelector('.confirm-dialog .modal-body')?.textContent ?? ''");
  check(detachDialogText.includes('新问题会继承当前标题、摘要和目录'), 'mock detach confirm copy');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"detach-dialog-confirm\"]')");
  await waitFor(cdp, "!document.querySelector('.confirm-dialog') && document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.phase === 'active'", 'mock undo toast active', 8000);
  const toast1 = await evaluate(
    cdp,
    `(() => { const t = document.querySelector('[data-testid="undo-toast"]'); return { text: t?.textContent ?? '', newId: Number(t?.dataset.newQuestionId), occId: Number(t?.dataset.occurrenceId), targetId: Number(t?.dataset.targetQuestionId), hasUndo: Boolean(document.querySelector('[data-testid="undo-btn"]')) }; })()`,
  );
  check(toast1.text.includes(`已移出《${newTitle}》，将作为新问题`) && toast1.targetId === 9001 && toast1.newId !== 9001 && toast1.hasUndo, 'mock detach undo toast target original id', JSON.stringify(toast1));
  await waitFor(cdp, "document.querySelectorAll('.preview .occurrence-row').length === 1", 'mock detail decremented after detach', 8000);
  await clickExpr(cdp, "document.querySelector('[data-testid=\"undo-btn\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.phase === 'success'", 'mock undo success', 8000);
  const toast2 = await evaluate(cdp, "document.querySelector('[data-testid=\"undo-toast\"]')?.textContent ?? ''");
  check(toast2.includes(`已撤销，讨论已回到《${newTitle}》`), 'mock undo success copy', toast2);
  await waitFor(cdp, "document.querySelectorAll('.preview .occurrence-row').length === 2", 'mock detail restored after undo', 8000);
  await waitFor(cdp, "!document.querySelector('[data-testid=\"undo-toast\"]')", 'mock undo toast auto hidden', 7000);

  // 再次移出 → 查看（不关闭 Toast）→ 新问题里 并入 原问题（A-23 + RelinkDialog）
  await clickExpr(cdp, detachExpr);
  await waitFor(cdp, "document.querySelector('[data-testid=\"detach-dialog-confirm\"]')", 'mock detach dialog 2');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"detach-dialog-confirm\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.phase === 'active'", 'mock undo toast 2', 8000);
  const newId2 = await evaluate(cdp, "Number(document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.newQuestionId)");
  await clickExpr(cdp, "[...document.querySelectorAll('[data-testid=\"undo-toast\"] button')].find((b) => b.textContent.trim() === '查看')");
  await waitFor(cdp, `location.pathname === '/questions/${newId2}' && document.querySelectorAll('.preview .occurrence-row').length === 1 && document.querySelector('.preview-title')?.textContent === ${JSON.stringify(newTitle)}`, 'mock view new question with toast', 10000);
  const stillToast = await evaluate(cdp, "document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.phase === 'active'");
  check(stillToast === true, 'mock view keeps undo toast active');
  await clickExpr(cdp, "[...document.querySelectorAll('.occ-action')].find((b) => b.dataset.testid && b.dataset.testid.startsWith('relink-btn'))");
  await waitFor(cdp, "document.querySelector('.relink-dialog') && document.querySelectorAll('.relink-row').length > 0", 'mock relink dialog', 10000);
  const relinkInfo = await evaluate(
    cdp,
    `(() => ({ warning: document.querySelector('.relink-warning')?.textContent ?? '', ids: [...document.querySelectorAll('.relink-row')].map((r) => Number(r.dataset.candidateId)), confirmDisabled: document.querySelector('[data-testid="relink-confirm-btn"]')?.disabled }))()`,
  );
  check(relinkInfo.warning.includes('这是该问题唯一的讨论') && !relinkInfo.ids.includes(newId2) && relinkInfo.confirmDisabled === true, 'mock relink dialog excludes self and warns single occurrence', JSON.stringify(relinkInfo));
  // 滚回 Toast 消失前完成：点“并入后 Toast 会保留”，不，先选原问题再并入；若 Toast 已超时不影响 relink
  const picked = await clickExpr(
    cdp,
    "[...document.querySelectorAll('.relink-row')].find((r) => r.textContent.includes(" + JSON.stringify(newTitle) + "))",
  );
  if (!picked) {
    // 原问题若不在前 20 条，用搜索框找
    await setInput(cdp, '.relink-search input', newTitle);
    await waitFor(cdp, "[...document.querySelectorAll('.relink-row')].some((r) => r.textContent.includes(" + JSON.stringify(newTitle) + "))", 'mock relink original candidate searched', 8000);
    await clickExpr(cdp, "[...document.querySelectorAll('.relink-row')].find((r) => r.textContent.includes(" + JSON.stringify(newTitle) + "))");
  }
  await waitFor(cdp, "!document.querySelector('[data-testid=\"relink-confirm-btn\"]')?.disabled", 'mock relink selected');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"relink-confirm-btn\"]')");
  await waitFor(cdp, "!document.querySelector('.relink-dialog')", 'mock relink submitted', 8000);
  await waitFor(cdp, "location.pathname === '/'", 'mock source deleted navigates list', 8000);
  await waitFor(cdp, "document.querySelector('[data-testid=\"app-toast\"]')?.textContent?.includes('已并入《') && document.querySelector('[data-testid=\"app-toast\"]')?.textContent?.includes('已移除')", 'mock relink toast', 5000);
  await clickExpr(cdp, "document.querySelector('.question-row[href^=\"/questions/9001\"]')");
  await waitFor(cdp, "location.pathname === '/questions/9001' && document.querySelectorAll('.preview .occurrence-row').length === 2", 'mock original restored after relink', 10000);
  report.passed.push('mock view + relink dialog merges back into original and deletes empty source');

  // 5 秒纯前端超时：不点撤销，Toast 自动消失且不提示失败
  await clickExpr(cdp, detachExpr);
  await waitFor(cdp, "document.querySelector('[data-testid=\"detach-dialog-confirm\"]')", 'mock detach dialog 3');
  await clickExpr(cdp, "document.querySelector('[data-testid=\"detach-dialog-confirm\"]')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"undo-toast\"]')?.dataset.phase === 'active'", 'mock undo toast 3', 8000);
  const t0 = Date.now();
  await waitFor(cdp, "!document.querySelector('[data-testid=\"undo-toast\"]')", 'mock undo toast timeout hidden', 8000);
  const elapsed = Date.now() - t0;
  const afterTimeout = await evaluate(cdp, "({ rows: document.querySelectorAll('.preview .occurrence-row').length, errorToast: document.querySelector('.app-toast.toast-error')?.textContent ?? '' })");
  check(elapsed >= 4300 && elapsed <= 7000 && afterTimeout.rows === 1 && afterTimeout.errorToast === '', 'mock undo expires after ~5s without error', JSON.stringify({ elapsed, afterTimeout }));
  report.details.undoTimeoutMs = elapsed;
  await waitFor(cdp, "!document.querySelector('[data-testid=\"app-toast\"]')", 'mock no toast after timeout', 5000);

  // 任务中心：过滤、详情、重试 → 幂等按钮禁用 → mock 完成
  await clickExpr(cdp, "document.querySelector('.nav-item[href=\"/tasks\"]')");
  await waitFor(cdp, "location.pathname === '/tasks' && document.querySelectorAll('.task-row').length > 0", 'mock tasks list', 10000);
  const mockTasks = await evaluate(cdp, "({ total: document.querySelector('[data-testid=\"tasks-total\"]')?.dataset.total, rows: document.querySelectorAll('.task-row').length })");
  check(Number(mockTasks.total) >= 8 && mockTasks.rows >= 8, 'mock tasks list total and rows', JSON.stringify(mockTasks));
  // 状态多选：failed + partial
  await clickExpr(cdp, "document.querySelector('[data-status-filter=\"failed\"]')");
  await clickExpr(cdp, "document.querySelector('[data-status-filter=\"partial\"]')");
  await waitFor(
    cdp,
    "document.querySelector('[data-status-filter=\"failed\"]')?.getAttribute('aria-pressed') === 'true' && document.querySelector('[data-status-filter=\"partial\"]')?.getAttribute('aria-pressed') === 'true' && document.querySelectorAll('.task-row').length === 2 && [...document.querySelectorAll('.task-row')].every((r) => ['failed','partial'].includes(r.dataset.jobStatus))",
    'mock tasks failed+partial filter',
    8000,
  );
  report.passed.push('mock tasks multi-status filter returns failed + partial');
  // 只保留 failed，然后重置
  await clickExpr(cdp, "document.querySelector('[data-status-filter=\"partial\"]')");
  await waitFor(cdp, "document.querySelectorAll('.task-row').length === 1 && document.querySelector('.task-row')?.dataset.jobStatus === 'failed'", 'mock tasks failed only', 8000);
  await clickExpr(cdp, "[...document.querySelectorAll('.task-filters button')].find((b) => b.textContent.includes('重置筛选'))");
  await waitFor(cdp, "document.querySelectorAll('.task-row').length >= 8", 'mock tasks reset', 8000);
  // 会话过滤
  await setInput(cdp, '#tasks-conversation-filter', '7001');
  await waitFor(
    cdp,
    "document.querySelectorAll('.task-row').length >= 2 && [...document.querySelectorAll('.task-row')].every((r) => r.textContent.includes('会话 7001 ·'))",
    'mock tasks conversation filter',
    8000,
  );
  await clickExpr(cdp, "[...document.querySelectorAll('.task-filters button')].find((b) => b.textContent.includes('重置筛选'))");
  await waitFor(cdp, "document.querySelectorAll('.task-row').length >= 8", 'mock tasks reset 2', 8000);
  // 只筛 failed，打开任务 #104
  await clickExpr(cdp, "document.querySelector('[data-status-filter=\"failed\"]')");
  await waitFor(cdp, "document.querySelectorAll('.task-row').length === 1 && document.querySelector('.task-row')?.dataset.jobStatus === 'failed'", 'mock tasks failed for retry', 8000);
  const failedJobId = await evaluate(cdp, "document.querySelector('.task-row')?.dataset.jobId");
  await clickExpr(cdp, "document.querySelector('.task-row')");
  await waitFor(cdp, "document.querySelector('[data-testid=\"job-detail-drawer\"]') && document.querySelectorAll('.job-field').length === 17", 'mock job drawer', 8000);
  const jobBefore = await evaluate(cdp, "({ status: document.querySelector('[data-testid=\"job-detail-drawer\"]')?.dataset.jobStatus, retryDisabled: document.querySelector('[data-testid=\"job-retry-btn\"]')?.disabled, canRetry: document.querySelector('.job-field[data-field=\"can_retry\"] dd')?.textContent ?? '', stats: [...document.querySelectorAll('.job-stat dt')].map((e) => e.textContent) })");
  check(jobBefore.status === 'failed' && jobBefore.retryDisabled === false && /true/.test(jobBefore.canRetry) && jobBefore.stats.length > 0, 'mock job detail A-17 + can_retry', JSON.stringify(jobBefore));
  // 连点两次（第二次应被在途守卫忽略），第一次进入 queued
  await evaluate(cdp, "(() => { const b = document.querySelector('[data-testid=\"job-retry-btn\"]'); b.click(); b.click(); return true; })()");
  await waitFor(cdp, "document.querySelector('[data-testid=\"app-toast\"]') === null && document.querySelector('.task-retry-result')?.textContent?.includes('已重新加入队列')", 'mock retry notice', 6000);
  await waitFor(cdp, "document.querySelector('[data-testid=\"job-detail-drawer\"]')?.dataset.jobStatus === 'queued' && document.querySelector('[data-testid=\"job-retry-btn\"]')?.disabled === true", 'mock retry queued and disabled', 6000);
  await waitFor(cdp, "document.querySelector('[data-testid=\"job-detail-drawer\"]')?.dataset.jobStatus === 'succeeded'", 'mock retried job completes', 12000);
  const jobAfter = await evaluate(cdp, "({ hint: document.querySelector('.job-retry-hint')?.textContent ?? '', canRetry: document.querySelector('.job-field[data-field=\"can_retry\"] dd')?.textContent ?? '' })");
  check(/无需重试/.test(jobAfter.hint) && /false/.test(jobAfter.canRetry), 'mock retried job ends succeeded with retry disabled', JSON.stringify({ failedJobId, jobAfter }));
  await clickExpr(cdp, "document.querySelector('[aria-label=\"关闭任务详情\"]')");
  await waitFor(cdp, "!document.querySelector('[data-testid=\"job-detail-drawer\"]')", 'mock job drawer closed');
}

async function main() {
  const errors = [];
  const { cdp, child } = await launch(MODE === 'mock' ? 9446 : 9445, errors);
  try {
    if (MODE === 'mock') await runMock(cdp);
    else await runReal(cdp);
  } catch (error) {
    report.failures.push(`uncaught: ${error.message}`);
  } finally {
    cdp.close();
    try {
      child.kill();
    } catch {
      // ignore
    }
  }
  report.consoleErrors = errors;
  if (errors.length > 0) report.failures.push(`console errors: ${errors.slice(0, 3).join(' | ')}`);
  console.log(JSON.stringify(report, null, 2));
  if (report.failures.length > 0) process.exitCode = 1;
}

await main();
