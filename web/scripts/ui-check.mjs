/**
 * 浏览器自检（开发工具，不参与构建）：
 * 用 Chrome headless + CDP 验证三档栏宽、目录抽屉、分页、搜索、预览折叠、真实数据与 401 跳转。
 * 用法：
 *   node scripts/ui-check.mjs mock [baseUrl]
 *   node scripts/ui-check.mjs real [baseUrl]
 *   node scripts/ui-check.mjs auth [baseUrl]
 *   node scripts/ui-check.mjs measure [baseUrl] [width]
 *
 * baseUrl 默认 http://127.0.0.1:5173（Vite 已固定监听 127.0.0.1）；
 * 也可用环境变量 LENS_WEB_URL 覆盖，避免 127.0.0.1 与 ::1 不一致导致超时。
 * LENS_REPORT_OUT 可另存 UTF-8 的 JSON 报告（中文控制台代码页会破坏输出）。
 */
import { spawn } from 'node:child_process';
import fs from 'node:fs';
import os from 'node:os';
import path from 'node:path';

const CHROME = 'C:/Program Files/Google/Chrome/Application/chrome.exe';
const DEBUG_PORT = 9333;
const OUT_DIR = path.join(os.tmpdir(), 'opencode', 'lens-shots');
const BASE = (process.env.LENS_WEB_URL ?? 'http://127.0.0.1:5173').replace(/\/+$/, '');
const urlOf = (pathname) => new URL(pathname, `${BASE}/`).href;
const sleep = (ms) => new Promise((resolve) => setTimeout(resolve, ms));

function launchChrome() {
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), 'lens-cdp-'));
  const child = spawn(
    CHROME,
    [
      '--headless=new',
      '--disable-gpu',
      '--hide-scrollbars',
      '--no-first-run',
      '--no-default-browser-check',
      `--remote-debugging-port=${DEBUG_PORT}`,
      `--user-data-dir=${profile}`,
      'about:blank',
    ],
    { stdio: 'ignore' },
  );
  return { child, profile };
}

async function getWebSocketUrl() {
  for (let attempt = 0; attempt < 60; attempt += 1) {
    try {
      const targets = await fetch(`http://127.0.0.1:${DEBUG_PORT}/json/list`).then((res) => res.json());
      const page = targets.find((target) => target.type === 'page');
      if (page?.webSocketDebuggerUrl) return page.webSocketDebuggerUrl;
    } catch {
      // Chrome 还没起来
    }
    await sleep(200);
  }
  throw new Error('Chrome CDP 未就绪');
}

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
  for (let attempt = 0; attempt < 80; attempt += 1) {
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
  while (Date.now() - started < timeoutMs) {
    if (await evaluate(cdp, expression)) return;
    await sleep(150);
  }
  throw new Error(`等待超时: ${label}`);
}

async function screenshot(cdp, name) {
  fs.mkdirSync(OUT_DIR, { recursive: true });
  const shot = await cdp.send('Page.captureScreenshot', { format: 'png' });
  const file = path.join(OUT_DIR, name);
  fs.writeFileSync(file, Buffer.from(shot.data, 'base64'));
  return file;
}

/** 控制台在中文代码页会破坏 JSON，LENS_REPORT_OUT 可另存一份 UTF-8 报告。 */
function emit(report) {
  const json = JSON.stringify(report, null, 2);
  const out = process.env.LENS_REPORT_OUT;
  if (out) fs.writeFileSync(out, json, 'utf8');
  console.log(json);
}

async function setViewport(cdp, width, height = 900) {
  await cdp.send('Emulation.setDeviceMetricsOverride', {
    width,
    height,
    deviceScaleFactor: 1,
    mobile: false,
    screenWidth: width,
    screenHeight: height,
  });
  await sleep(250);
}

async function measureColumns(cdp) {
  return evaluate(
    cdp,
    `(() => {
      const grid = document.querySelector('.three-column');
      const list = document.querySelector('.col-list');
      const preview = document.querySelector('.col-preview');
      const category = document.querySelector('.col-category');
      return {
        grid: grid ? getComputedStyle(grid).gridTemplateColumns : null,
        category: category ? category.getBoundingClientRect().width : null,
        list: list ? list.getBoundingClientRect().width : null,
        preview: preview ? preview.getBoundingClientRect().width : null,
        header: document.querySelector('.app-header')?.getBoundingClientRect().height ?? null,
      };
    })()`,
  );
}

async function scrollListToEnd(cdp, rounds = 8) {
  for (let round = 0; round < rounds; round += 1) {
    await evaluate(
      cdp,
      "(() => { const body = document.querySelector('.question-list-body'); if (body) body.scrollTop = body.scrollHeight; return true; })()",
    );
    await sleep(800);
    const ended = await evaluate(cdp, "Boolean(document.querySelector('.list-end'))");
    if (ended) return true;
  }
  return false;
}

async function runMockChecks() {
  const { child } = launchChrome();
  const cdp = connect(await getWebSocketUrl());
  const report = {
    base: BASE,
    widths: {},
    drawer: null,
    pagination: null,
    search: null,
    preview: null,
    screenshots: [],
  };

  try {
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');

    for (const width of [1440, 1280, 1024]) {
      await setViewport(cdp, width, 900);
      await navigate(cdp, urlOf('/'));
      await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", '列表首屏');
      report.widths[width] = await measureColumns(cdp);
      report.screenshots.push(await screenshot(cdp, `ui-${width}.png`));

      if (width === 1024) {
        await evaluate(cdp, "document.querySelector('.rail-btn[aria-label=\"展开目录\"]').click()");
        await waitFor(cdp, "Boolean(document.querySelector('.category-drawer'))", '目录抽屉');
        report.drawer = await evaluate(
          cdp,
          `(() => {
            const drawer = document.querySelector('.category-drawer');
            return {
              width: drawer.getBoundingClientRect().width,
              rows: drawer.querySelectorAll('.tree-row').length,
              visible: getComputedStyle(drawer).display !== 'none',
            };
          })()`,
        );
        await evaluate(cdp, "window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))");
        await sleep(250);
        report.drawer.closed = await evaluate(cdp, "!document.querySelector('.category-drawer')");
        report.screenshots.push(await screenshot(cdp, 'ui-1024-drawer-closed.png'));
      }
    }

    await setViewport(cdp, 1440, 900);
    await navigate(cdp, urlOf('/'));
    await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", '列表首屏');

    report.tree = await evaluate(
      cdp,
      `(() => {
        const rowByName = (name) => [...document.querySelectorAll('.tree-row')].find((row) => row.querySelector('.tree-label')?.textContent === name);
        const before = document.querySelectorAll('.tree-row').length;
        rowByName('编程开发')?.querySelector('.tree-chevron')?.click();
        return { before };
      })()`,
    );
    await sleep(300);
    report.tree.afterCollapse = await evaluate(cdp, "document.querySelectorAll('.tree-row').length");
    await evaluate(
      cdp,
      `(() => {
        const row = [...document.querySelectorAll('.tree-row')].find((item) => item.querySelector('.tree-label')?.textContent === '编程开发');
        row?.querySelector('.tree-chevron')?.click();
        return true;
      })()`,
    );
    await sleep(300);
    report.tree.afterExpand = await evaluate(cdp, "document.querySelectorAll('.tree-row').length");
    await evaluate(
      cdp,
      `(() => {
        const row = [...document.querySelectorAll('.tree-row')].find((item) => item.querySelector('.tree-label')?.textContent === 'Gin');
        row?.click();
        return true;
      })()`,
    );
    await waitFor(cdp, "document.querySelector('.list-title')?.textContent === 'Gin'", '目录过滤');
    await sleep(500);
    report.tree.selection = await evaluate(
      cdp,
      `({
        title: document.querySelector('.list-title')?.textContent ?? null,
        rows: document.querySelectorAll('.question-row').length,
        count: document.querySelector('.list-count')?.textContent ?? null,
        search: location.search,
        selected: document.querySelector('.tree-row.is-selected .tree-label')?.textContent ?? null,
      })`,
    );

    await setViewport(cdp, 1440, 900);
    await navigate(cdp, urlOf('/'));
    await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", '列表首屏');

    const mockEnded = await scrollListToEnd(cdp, 6);
    report.pagination = await evaluate(
      cdp,
      `(() => {
        const rows = [...document.querySelectorAll('.question-row')];
        const hrefs = rows.map((row) => row.getAttribute('href'));
        const summaries = [...document.querySelectorAll('.question-row-summary')].map((node) => Array.from(node.textContent).length);
        return {
          rows: rows.length,
          unique: new Set(hrefs).size,
          duplicates: hrefs.length - new Set(hrefs).size,
          endText: document.querySelector('.list-end')?.textContent ?? null,
          countLabel: document.querySelector('.list-count')?.textContent ?? null,
          maxSummaryChars: summaries.length ? Math.max(...summaries) : 0,
          statusBadges: [...new Set([...document.querySelectorAll('.status-badge')].map((node) => node.textContent))],
        };
      })()`,
    );
    report.pagination.ended = mockEnded;

    await evaluate(
      cdp,
      `(() => {
        const input = document.querySelector('.search-field input');
        const setter = Object.getOwnPropertyDescriptor(window.HTMLInputElement.prototype, 'value').set;
        setter.call(input, 'gin');
        input.dispatchEvent(new Event('input', { bubbles: true }));
        return true;
      })()`,
    );
    await sleep(900);
    report.search = await evaluate(
      cdp,
      `(() => {
        const rows = [...document.querySelectorAll('.question-row')];
        return {
          rows: rows.length,
          titles: rows.map((row) => row.querySelector('.question-row-title')?.textContent),
          countLabel: document.querySelector('.list-count')?.textContent ?? null,
        };
      })()`,
    );
    report.screenshots.push(await screenshot(cdp, 'ui-search-gin.png'));

    await navigate(cdp, urlOf('/questions/9001'));
    await waitFor(cdp, "Boolean(document.querySelector('.preview-title'))", '预览标题');
    report.preview = await evaluate(
      cdp,
      `(() => {
        const wide = document.documentElement.scrollWidth <= window.innerWidth;
        return {
          title: document.querySelector('.preview-title')?.textContent ?? null,
          breadcrumb: document.querySelector('.preview-breadcrumb')?.textContent ?? null,
          occurrences: document.querySelectorAll('.occurrence-row').length,
          platform: document.querySelector('.platform-badge')?.textContent?.trim() ?? null,
          collapsed: Boolean(document.querySelector('.answer-collapse.is-collapsed')),
          expandLabel: document.querySelector('.expand-btn')?.textContent ?? null,
          foldedTextChars: Array.from(document.querySelector('.answer-collapse')?.textContent ?? '').length,
          openOriginal: Boolean(document.querySelector('.preview-actions a.btn-secondary')),
          categorySelected: document.querySelector('.tree-row.is-selected .tree-label')?.textContent ?? null,
          noHorizontalOverflow: wide,
        };
      })()`,
    );
    await evaluate(cdp, "document.querySelector('.expand-btn').click()");
    await sleep(400);
    report.preview.afterExpand = await evaluate(
      cdp,
      `(() => {
        const pre = document.querySelector('.markdown-body pre');
        return {
          collapsed: Boolean(document.querySelector('.answer-collapse.is-collapsed')),
          fullTextChars: Array.from(document.querySelector('.answer-collapse')?.textContent ?? '').length,
          codeBlocks: document.querySelectorAll('.markdown-body pre').length,
          codeOverflowX: pre ? getComputedStyle(pre).overflowX : null,
          codeInlineScroll: pre ? pre.scrollWidth > pre.clientWidth : null,
          tables: document.querySelectorAll('.md-table-wrap').length,
          noHorizontalOverflow: document.documentElement.scrollWidth <= window.innerWidth,
        };
      })()`,
    );
    await evaluate(cdp, "document.querySelector('.markdown-body pre')?.scrollIntoView({ block: 'center' })");
    await sleep(300);
    report.screenshots.push(await screenshot(cdp, 'ui-preview-expanded.png'));

    await navigate(cdp, urlOf('/questions/9005'));
    await waitFor(cdp, "Boolean(document.querySelector('.preview-title'))", '跨平台预览');
    report.crossPlatform = await evaluate(
      cdp,
      `(() => {
        const rows = [...document.querySelectorAll('.occurrence-row')];
        return {
          title: document.querySelector('.preview-title')?.textContent ?? null,
          platforms: rows.map((row) => row.querySelector('.platform-badge')?.textContent?.trim() ?? null),
          mergedTags: document.querySelectorAll('.merged-tag').length,
        };
      })()`,
    );
    report.screenshots.push(await screenshot(cdp, 'ui-preview-cross-platform.png'));
  } finally {
    cdp.close();
    child.kill();
  }

  emit(report);
}

async function runAuthChecks(target) {
  const { child } = launchChrome();
  const cdp = connect(await getWebSocketUrl());
  const report = { base: BASE, missingToken: null, wrongToken: null, screenshots: [] };

  try {
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await setViewport(cdp, 1280, 900);
    await navigate(cdp, target);
    await evaluate(cdp, 'localStorage.clear(); location.reload(); true');
    await sleep(1800);
    report.missingToken = await evaluate(
      cdp,
      `({
        path: location.pathname + location.search,
        banner: document.querySelector('.notice-warning')?.textContent?.trim() ?? null,
        tokenFieldFocused: document.activeElement?.id === 'api-token',
        hasMockPill: Boolean(document.querySelector('.mock-pill')),
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'auth-missing-token.png'));

    await evaluate(cdp, "localStorage.setItem('lens.token', 'wrong-token-for-ui-check'); location.reload(); true");
    await sleep(3000);
    report.wrongToken = await evaluate(
      cdp,
      `({
        path: location.pathname + location.search,
        banner: document.querySelector('.notice-warning')?.textContent?.trim() ?? null,
        tokenFieldFocused: document.activeElement?.id === 'api-token',
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'auth-wrong-token.png'));
    await evaluate(cdp, 'localStorage.clear(); true');
  } finally {
    cdp.close();
    child.kill();
  }

  emit(report);
}

async function runMeasure(target, width) {
  const { child } = launchChrome();
  const cdp = connect(await getWebSocketUrl());
  try {
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await setViewport(cdp, width, 900);
    await navigate(cdp, target);
    await waitFor(
      cdp,
      "document.querySelectorAll('.question-row').length > 0 || Boolean(document.querySelector('.preview-title'))",
      '页面内容',
    );
    const report = await evaluate(
      cdp,
      `(() => {
        const limit = window.innerWidth + 1;
        const offenders = [...document.querySelectorAll('*')]
          .map((el) => ({
            tag: el.tagName.toLowerCase(),
            cls: typeof el.className === 'string' ? el.className : '',
            right: Math.round(el.getBoundingClientRect().right),
            width: Math.round(el.getBoundingClientRect().width),
          }))
          .filter((item) => item.right > limit)
          .slice(0, 15);
        return {
          innerWidth: window.innerWidth,
          scrollWidth: document.documentElement.scrollWidth,
          bodyScrollWidth: document.body.scrollWidth,
          offenders,
        };
      })()`,
    );
    report.screenshots = [await screenshot(cdp, `measure-${width}.png`)];
    emit(report);
  } finally {
    cdp.close();
    child.kill();
  }
}

async function runRealChecks(target) {
  const { child } = launchChrome();
  const cdp = connect(await getWebSocketUrl());
  const report = { base: BASE, screenshots: [] };
  try {
    await cdp.send('Page.enable');
    await cdp.send('Runtime.enable');
    await setViewport(cdp, 1440, 900);
    await navigate(cdp, target);
    await evaluate(cdp, "localStorage.setItem('lens.token', 'dev-token'); localStorage.removeItem('lens.api_base'); true");
    await navigate(cdp, target);
    await waitFor(
      cdp,
      "document.querySelectorAll('.question-row').length > 0 || Boolean(document.querySelector('.error-state-title'))",
      '真实工作台',
    );
    await sleep(700);

    report.workspace = await evaluate(
      cdp,
      `(() => {
        const rows = [...document.querySelectorAll('.question-row')];
        const treeRows = [...document.querySelectorAll('.tree-row')];
        const treeCounts = treeRows
          .filter((row) => row.querySelector('.tree-label')?.textContent !== '全部问题')
          .map((row) => ({
            name: row.querySelector('.tree-label')?.textContent?.trim() ?? null,
            count: Number((row.querySelector('.tree-count')?.textContent ?? '0').replace(/[^0-9]/g, '')),
            system: row.classList.contains('is-system'),
          }));
        return {
          path: location.pathname,
          rows: rows.length,
          uniqueRows: new Set(rows.map((row) => row.getAttribute('href'))).size,
          countLabel: document.querySelector('.list-count')?.textContent ?? null,
          paneTotal: document.querySelector('.question-list-pane')?.getAttribute('data-total') ?? null,
          statusCounts: document.querySelector('.question-list-pane')?.getAttribute('data-status-counts') ?? null,
          treeCounts,
          treeSum: treeCounts.reduce((sum, item) => sum + item.count, 0),
          lastTreeLabel: treeRows.at(-1)?.querySelector('.tree-label')?.textContent?.trim() ?? null,
          lastTreeIsSystem: treeRows.at(-1)?.classList.contains('is-system') ?? false,
          categoryError: document.querySelector('.category-error .error-state-title')?.textContent ?? null,
          listError: document.querySelector('.question-list-body .error-state-title')?.textContent ?? null,
        };
      })()`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-workspace-1440.png'));

    const ended = await scrollListToEnd(cdp, 6);
    report.afterScroll = await evaluate(
      cdp,
      `({
        rows: document.querySelectorAll('.question-row').length,
        uniqueRows: new Set([...document.querySelectorAll('.question-row')].map((row) => row.getAttribute('href'))).size,
        endText: document.querySelector('.list-end')?.textContent ?? null,
        loadMoreError: document.querySelector('.list-footer .btn-ghost')?.textContent ?? null,
      })`,
    );
    report.afterScroll.ended = ended;
    report.screenshots.push(await screenshot(cdp, 'real-workspace-bottom.png'));

    // 状态筛选：待重试
    await evaluate(
      cdp,
      `(() => {
        const select = [...document.querySelectorAll('.list-tools select')].find((el) => el.getAttribute('aria-label') === '按状态筛选');
        if (!select) return false;
        select.value = 'needs_retry';
        select.dispatchEvent(new Event('change', { bubbles: true }));
        return true;
      })()`,
    );
    await sleep(1200);
    report.statusFilter = await evaluate(
      cdp,
      `(() => {
        const rows = [...document.querySelectorAll('.question-row')];
        return {
          rows: rows.length,
          countLabel: document.querySelector('.list-count')?.textContent ?? null,
          statuses: [...new Set(rows.map((row) => row.querySelector('.status-badge')?.textContent?.trim()))],
        };
      })()`,
    );

    await setViewport(cdp, 1440, 900);
    await navigate(cdp, urlOf('/'));
    await sleep(1200);
    await waitFor(cdp, "document.querySelectorAll('.question-row').length > 0", '列表首屏');

    const firstHref = await evaluate(cdp, "document.querySelector('.question-row')?.getAttribute('href')");
    await evaluate(cdp, "document.querySelector('.question-row').click()");
    await waitFor(cdp, "Boolean(document.querySelector('.preview-title'))", '预览标题');
    await sleep(400);
    report.preview = await evaluate(
      cdp,
      `(() => {
        const link = document.querySelector('.preview-actions a.btn-secondary');
        const activeOccurrence = document.querySelector('.occurrence-row.is-active');
        return {
          path: location.pathname + location.search,
          title: document.querySelector('.preview-title')?.textContent ?? null,
          categorySelected: document.querySelector('.tree-row.is-selected .tree-label')?.textContent ?? null,
          occurrences: document.querySelectorAll('.occurrence-row').length,
          activeOccurrence: activeOccurrence?.querySelector('.occurrence-title')?.textContent ?? null,
          platform: document.querySelector('.occurrence-row .platform-badge')?.textContent?.trim() ?? null,
          representativePlatform: document.querySelector('.representative-bar .platform-badge')?.textContent?.trim() ?? null,
          originalHref: link?.getAttribute('href') ?? null,
          originalTarget: link?.getAttribute('target') ?? null,
          originalRel: link?.getAttribute('rel') ?? null,
          emptyAnswer: document.querySelector('.answer-empty')?.textContent?.trim() ?? null,
          answerChars: Array.from(document.querySelector('.answer-collapse')?.textContent ?? '').length,
          expandLabel: document.querySelector('.expand-btn')?.textContent ?? null,
        };
      })()`,
    );
    report.preview.firstHref = firstHref;
    report.screenshots.push(await screenshot(cdp, 'real-preview.png'));

    // 一条有正文的 ready 问题，确认真实回答能渲染
    const readyId = await evaluate(
      cdp,
      `fetch('/api/v1/questions?page_size=1&display_status=ready', { headers: { Authorization: 'Bearer dev-token' } })
        .then((res) => res.json())
        .then((json) => json.data.items[0]?.id ?? null)`,
    );
    await navigate(cdp, urlOf(`/questions/${readyId}`));
    await waitFor(cdp, "Boolean(document.querySelector('.preview-title'))", 'ready 预览');
    await sleep(500);
    report.readyPreview = await evaluate(
      cdp,
      `({
        title: document.querySelector('.preview-title')?.textContent ?? null,
        questionText: document.querySelector('.question-quote')?.textContent?.trim() ?? null,
        answerChars: Array.from(document.querySelector('.answer-collapse')?.textContent ?? '').length,
        answerSample: (document.querySelector('.answer-collapse')?.textContent ?? '').trim().slice(0, 40),
        platform: document.querySelector('.representative-bar .platform-badge')?.textContent?.trim() ?? null,
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-preview-ready.png'));

    // 深链：直接打开同一问题，目录应自动选中
    const deepUrl = new URL(firstHref, `${BASE}/`).href;
    await navigate(cdp, deepUrl);
    await waitFor(cdp, "Boolean(document.querySelector('.preview-title'))", '深链预览');
    await sleep(800);
    report.deepLink = await evaluate(
      cdp,
      `({
        path: location.pathname + location.search,
        title: document.querySelector('.preview-title')?.textContent ?? null,
        categorySelected: document.querySelector('.tree-row.is-selected .tree-label')?.textContent ?? null,
        listTitle: document.querySelector('.list-title')?.textContent ?? null,
        selectedRow: Boolean(document.querySelector('.question-row.is-selected')),
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-deeplink.png'));

    // 30001：问题不存在
    await navigate(cdp, urlOf('/questions/999999'));
    await waitFor(cdp, "Boolean(document.querySelector('.empty-state-title'))", '30001 空态');
    report.notFound = await evaluate(
      cdp,
      `({
        path: location.pathname,
        title: document.querySelector('.empty-state-title')?.textContent ?? null,
        desc: document.querySelector('.empty-state-desc')?.textContent ?? null,
        back: document.querySelector('.empty-state-action a')?.getAttribute('href') ?? null,
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-30001.png'));

    // 10005：拦截 A-08 返回分页失效，确认列表给出重置入口
    const errorBody = Buffer.from(
      JSON.stringify({
        code: 10005,
        message: '分页参数不正确',
        data: null,
        request_id: 'ui-check-injected',
      }),
      'utf8',
    ).toString('base64');
    cdp.on('Fetch.requestPaused', (params) => {
      void cdp.send('Fetch.fulfillRequest', {
        requestId: params.requestId,
        responseCode: 400,
        responseHeaders: [
          { name: 'Content-Type', value: 'application/json; charset=utf-8' },
          { name: 'Access-Control-Allow-Origin', value: '*' },
        ],
        body: errorBody,
      });
    });
    await cdp.send('Fetch.enable', {
      patterns: [{ urlPattern: '*api/v1/questions*', requestStage: 'Request' }],
    });
    await navigate(cdp, urlOf('/'));
    await waitFor(cdp, "Boolean(document.querySelector('.error-state-title'))", '10005 列表错误卡');
    report.cursorInvalid = await evaluate(
      cdp,
      `({
        title: document.querySelector('.error-state-title')?.textContent ?? null,
        desc: document.querySelector('.error-state-desc')?.textContent ?? null,
        retryLabel: document.querySelector('.error-state .btn')?.textContent?.trim() ?? null,
        countLabel: document.querySelector('.list-count')?.textContent ?? null,
        listEmptyState: Boolean(document.querySelector('.question-list-body .empty-state')),
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-10005.png'));
    await cdp.send('Fetch.disable');

    // 会话页真实数据
    await navigate(cdp, urlOf('/conversations'));
    await waitFor(
      cdp,
      "Boolean(document.querySelector('.conversation-row')) || Boolean(document.querySelector('.error-state'))",
      '真实会话列表',
    );
    report.conversations = await evaluate(
      cdp,
      `({
        path: location.pathname,
        rows: document.querySelectorAll('.conversation-row').length,
        firstTitle: document.querySelector('.conversation-title')?.textContent ?? null,
        stats: document.querySelector('.page-stats')?.textContent?.replace(/\\s+/g, ' ').trim() ?? null,
        error: document.querySelector('.error-state-title')?.textContent ?? null,
      })`,
    );
    report.screenshots.push(await screenshot(cdp, 'real-conversations.png'));

    await evaluate(cdp, 'localStorage.clear(); true');
  } finally {
    cdp.close();
    child.kill();
  }
  emit(report);
}

const mode = process.argv[2];
const target = process.argv[3] ?? urlOf('/');
if (mode === 'mock') {
  await runMockChecks();
} else if (mode === 'auth') {
  await runAuthChecks(target);
} else if (mode === 'measure') {
  await runMeasure(target, Number(process.argv[4] ?? 390));
} else if (mode === 'real') {
  await runRealChecks(target);
} else {
  console.error('用法: node scripts/ui-check.mjs mock | real <url> | auth <url> | measure <url> <width>');
  process.exit(1);
}
