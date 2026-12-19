/**
 * Popup（docs/04 8.2）：状态机 + 采集入口 + 开关。
 * Popup 不持有 Token，也不直接 fetch；所有出网与凭据都在 Background。
 */
import './popup.css';
import {
  MSG,
  type MessageResponse,
  type PageSummary,
  type PublicState,
  type QueueStatus,
  type TestConnectionResult,
} from '../shared/messages';
import type { OverlayView } from '../content/overlay';
import { showsConfirmAction } from '../content/guard';
import { writeSettings } from '../shared/storage';

const app = document.getElementById('app')!;

function send<T>(message: { type: string; payload?: unknown }): Promise<MessageResponse<T>> {
  return new Promise((resolve) => {
    chrome.runtime.sendMessage(message, (response: MessageResponse<T> | undefined) => {
      if (chrome.runtime.lastError) {
        resolve({ ok: false, error: chrome.runtime.lastError.message ?? 'RUNTIME_ERROR' });
        return;
      }
      resolve(response ?? { ok: false, error: 'NO_RESPONSE' });
    });
  });
}

function activeTab(): Promise<chrome.tabs.Tab | undefined> {
  return new Promise((resolve) => {
    chrome.tabs.query({ active: true, currentWindow: true }, (tabs) => resolve(tabs[0]));
  });
}

function tabsSend<T>(tabId: number, message: unknown): Promise<T> {
  return new Promise((resolve, reject) => {
    chrome.tabs.sendMessage(tabId, message, (response: T) => {
      if (chrome.runtime.lastError) {
        reject(new Error(chrome.runtime.lastError.message ?? 'TAB_MESSAGE_FAILED'));
        return;
      }
      resolve(response);
    });
  });
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

const TONE_BY_MODE: Record<string, 'ok' | 'warn' | 'error' | 'info'> = {
  success: 'ok',
  partial: 'warn',
  'need-scroll': 'warn',
  failed: 'error',
  'no-messages': 'error',
  insufficient: 'info',
};

interface ViewModel {
  tone: 'ok' | 'warn' | 'error' | 'info' | 'muted';
  statusLine: string;
  title: string;
  meta: string;
  banner: { tone: 'info' | 'warn' | 'error'; text: string } | null;
  primary: { label: string; action: string; disabled?: boolean } | null;
  secondary: { label: string; action: string } | null;
  /** 守卫返回「未到顶部但消息数足够」时显示一次确认入口 */
  confirmSync: boolean;
  showAuto: boolean;
  showPause: boolean;
  autoCollect: boolean;
  paused: boolean;
  resultText: string;
  resultTone: 'ok' | 'warn' | 'error' | 'info';
}

let state: PublicState | null = null;
let queue: QueueStatus | null = null;
let summary: PageSummary | null = null;
let tabIsDeepSeek = false;
let busy = false;
let confirmAuto = false;
let lastView: OverlayView | null = null;
let health: { ok: boolean; message: string } | null = null;
let healthChecked = false;

function buildViewModel(): ViewModel {
  const s = state;
  const base: ViewModel = {
    tone: 'muted',
    statusLine: '正在读取状态…',
    title: '',
    meta: '',
    banner: null,
    primary: null,
    secondary: null,
    confirmSync: false,
    showAuto: false,
    showPause: false,
    autoCollect: false,
    paused: false,
    resultText: '',
    resultTone: 'info',
  };
  if (!s) return base;

  base.autoCollect = s.autoCollect;
  base.paused = s.paused;

  if (!s.tokenConfigured || s.serverUrl.trim().length === 0) {
    return {
      ...base,
      tone: 'error',
      statusLine: '还没连上本地服务',
      title: '还没连上本地服务',
      meta: '填好服务地址与访问令牌后即可采集。',
      banner: { tone: 'info', text: 'Token 只保存在扩展内部，页面脚本读不到。' },
      primary: { label: '打开设置', action: 'options' },
      resultText: queue && queue.pending > 0 ? `队列中还有 ${queue.pending} 批待同步` : '',
    };
  }

  if (!s.consentGranted) {
    return {
      ...base,
      tone: 'muted',
      statusLine: '采集默认关闭',
      title: '采集默认关闭',
      meta: '需要先读完隐私说明并同意，才会读取 DeepSeek 页面。',
      primary: { label: '开启 DeepSeek 采集', action: 'onboarding' },
      secondary: { label: '查看隐私说明', action: 'options' },
    };
  }

  if (health && !health.ok) {
    const tokenIssue = health.message.includes('令牌');
    return {
      ...base,
      tone: 'error',
      statusLine: tokenIssue ? '访问令牌不正确' : '连不上本地服务',
      title: tokenIssue ? '访问令牌不正确' : '连不上本地服务',
      meta: tokenIssue ? '在设置中更新令牌后重试。' : '请确认本地服务已启动。',
      banner: { tone: 'error', text: health.message },
      primary: { label: '打开设置', action: 'options' },
      secondary: { label: '重试', action: 'health-retry' },
    };
  }

  if (s.paused) {
    return {
      ...base,
      tone: 'muted',
      statusLine: '采集已暂停',
      title: '采集已暂停',
      meta: '已入库内容仍可在 Web 中浏览。',
      primary: { label: '恢复采集', action: 'resume' },
      secondary: { label: '打开问题索引', action: 'web' },
      showPause: true,
    };
  }

  if (!tabIsDeepSeek) {
    return {
      ...base,
      tone: 'muted',
      statusLine: '当前页面不是 DeepSeek',
      title: '当前页面不是 DeepSeek',
      meta: '打开一个 DeepSeek 对话页再采集。',
      primary: { label: '打开 DeepSeek', action: 'deepseek' },
      showAuto: true,
      showPause: true,
    };
  }

  const count = summary?.count ?? 0;
  const lastOutcome = s.lastOutcome;
  const resultTone = lastOutcome ? (TONE_BY_MODE[lastOutcome.status] ?? 'info') : 'info';

  return {
    ...base,
    tone: 'ok',
    statusLine: '已连接 · 采集已开启',
    title: summary?.title || '当前会话',
    meta: count > 0 ? `当前页已加载 ${count} 条消息` : '当前页还没有读到消息',
    banner: confirmAuto
      ? {
          tone: 'info',
          text: '开启后，你在这个标签页的新消息会在停止输入约 2 秒后自动同步。你仍然可以随时暂停。',
        }
      : null,
    primary: confirmAuto
      ? { label: '开启自动采集', action: 'auto-on' }
      : {
          label: busy ? '采集中…' : '采集当前会话',
          action: 'collect',
          disabled: busy || count === 0,
        },
    secondary: confirmAuto
      ? { label: '取消', action: 'auto-cancel' }
      : { label: '打开问题索引', action: 'web' },
    confirmSync: !confirmAuto && showsConfirmAction(lastView),
    showAuto: true,
    showPause: true,
    resultText:
      lastView?.message ??
      (lastOutcome
        ? lastOutcome.message
        : queue && queue.pending > 0
          ? `队列中还有 ${queue.pending} 批待同步`
          : ''),
    resultTone: lastView ? (TONE_BY_MODE[lastView.mode] ?? 'info') : resultTone,
  };
}

function render(): void {
  const vm = buildViewModel();

  app.innerHTML = `
    <div class="head">
      <span class="brand">◉ Lens</span>
      <span class="sub">DeepSeek</span>
      <span class="spacer"></span>
      <button class="link" data-action="options" aria-label="打开设置">设置</button>
    </div>
    <div class="status" data-tone="${vm.tone}">
      <span class="dot"></span><span>${escapeHtml(vm.statusLine)}</span>
    </div>
    <div class="body">
      <div>
        <p class="title">${escapeHtml(vm.title)}</p>
        <p class="meta">${escapeHtml(vm.meta)}</p>
      </div>
      ${vm.banner ? `<div class="banner" data-tone="${vm.banner.tone}">${escapeHtml(vm.banner.text)}</div>` : ''}
      ${vm.primary ? `<button class="primary" data-action="${vm.primary.action}" ${vm.primary.disabled ? 'disabled' : ''}>${escapeHtml(vm.primary.label)}</button>` : ''}
      ${vm.showAuto || vm.showPause ? '<div class="divider"></div>' : ''}
      ${
        vm.showAuto
          ? `<div class="row">
              <span class="label">自动采集<span class="hint">停止输入 2 秒后同步</span></span>
              <label class="switch">
                <input type="checkbox" data-toggle="auto" ${vm.autoCollect ? 'checked' : ''} aria-label="自动采集" />
                <span></span>
              </label>
            </div>`
          : ''
      }
      ${
        vm.showPause
          ? `<div class="row">
              <span class="label">暂停采集<span class="hint">只停止新数据，不删除已有内容</span></span>
              <label class="switch">
                <input type="checkbox" data-toggle="pause" ${vm.paused ? 'checked' : ''} aria-label="暂停采集" />
                <span></span>
              </label>
            </div>`
          : ''
      }
      ${vm.resultText ? `<p class="result" data-tone="${vm.resultTone}">${escapeHtml(vm.resultText)}</p>` : ''}
      ${vm.confirmSync ? '<button class="secondary" data-action="collect-confirm">仍然同步</button>' : ''}
      ${vm.secondary && !confirmAuto ? `<button class="secondary" data-action="${vm.secondary.action}">${escapeHtml(vm.secondary.label)}</button>` : ''}
      ${confirmAuto ? `<button class="secondary" data-action="auto-cancel">取消</button>` : ''}
    </div>
    <p class="foot">Token 只在扩展内部使用，页面脚本读不到</p>
  `;

  app.querySelectorAll<HTMLElement>('[data-action]').forEach((element) => {
    element.addEventListener('click', (event) => {
      event.preventDefault();
      void handleAction(element.dataset.action ?? '');
    });
  });

  app.querySelectorAll<HTMLInputElement>('[data-toggle="auto"]').forEach((input) => {
    input.addEventListener('change', () => {
      if (input.checked) {
        confirmAuto = true;
        render();
        return;
      }
      void setAuto(false);
    });
  });

  app.querySelectorAll<HTMLInputElement>('[data-toggle="pause"]').forEach((input) => {
    input.addEventListener('change', () => {
      void setPaused(input.checked);
    });
  });
}

async function handleAction(action: string): Promise<void> {
  switch (action) {
    case 'options':
      chrome.runtime.openOptionsPage();
      break;
    case 'onboarding':
      await chrome.tabs.create({ url: chrome.runtime.getURL('onboarding.html') });
      break;
    case 'web':
      if (state?.webUrl) await chrome.tabs.create({ url: state.webUrl });
      break;
    case 'deepseek':
      await chrome.tabs.create({ url: 'https://chat.deepseek.com/' });
      break;
    case 'resume':
      await send({ type: MSG.SET_PAUSED, payload: { paused: false } });
      await load();
      break;
    case 'auto-on':
      confirmAuto = false;
      await setAuto(true);
      break;
    case 'auto-cancel':
      confirmAuto = false;
      render();
      break;
    case 'collect':
      await collectNow(false);
      break;
    case 'collect-confirm':
      // 只在 need-scroll + requiresConfirmation 时出现；显式确认一次，默认拦截不变
      await collectNow(true);
      break;
    case 'health-retry':
      healthChecked = false;
      health = null;
      await load();
      break;
    default:
      break;
  }
}

async function setAuto(enabled: boolean): Promise<void> {
  await writeSettings({ autoCollect: enabled });
  await send({ type: MSG.SETTINGS_CHANGED });
  await load();
}

async function setPaused(paused: boolean): Promise<void> {
  await send({ type: MSG.SET_PAUSED, payload: { paused } });
  await load();
}

async function ensureContentScript(tabId: number): Promise<void> {
  try {
    await tabsSend(tabId, { type: MSG.GET_PAGE_SUMMARY });
  } catch {
    await chrome.scripting.executeScript({ target: { tabId }, files: ['content.js'] });
    await new Promise((resolve) => setTimeout(resolve, 250));
  }
}

async function collectNow(confirmIncremental = false): Promise<void> {
  if (busy) return;
  busy = true;
  lastView = null;
  render();

  try {
    const tab = await activeTab();
    if (!tab?.id) throw new Error('NO_TAB');
    await ensureContentScript(tab.id);
    const response = await tabsSend<MessageResponse<OverlayView>>(tab.id, {
      type: MSG.RUN_COLLECT,
      payload: { confirmIncremental },
    });
    if (response?.ok && response.data) {
      lastView = response.data;
    } else {
      lastView = { mode: 'failed', message: '采集没有完成，请到页面上看提示。' };
    }
  } catch {
    lastView = { mode: 'failed', message: '无法在这个页面采集，请刷新 DeepSeek 页面后重试。' };
  } finally {
    busy = false;
    await load();
  }
}

async function load(): Promise<void> {
  const stateResponse = await send<PublicState>({ type: MSG.GET_STATE });
  state = stateResponse.data ?? null;

  const queueResponse = await send<QueueStatus>({ type: MSG.QUEUE_STATUS });
  queue = queueResponse.data ?? null;

  const tab = await activeTab();
  tabIsDeepSeek = (tab?.url ?? '').startsWith('https://chat.deepseek.com/');
  summary = null;

  if (tabIsDeepSeek && tab?.id) {
    try {
      const response = await tabsSend<MessageResponse<PageSummary>>(tab.id, {
        type: MSG.GET_PAGE_SUMMARY,
      });
      summary = response?.data ?? null;
    } catch {
      summary = null;
    }
  }

  render();

  if (!healthChecked && state?.consentGranted && state.tokenConfigured) {
    healthChecked = true;
    const response = await send<TestConnectionResult>({ type: MSG.TEST_CONNECTION });
    health = response.data ?? { ok: false, message: '连不上本地服务，请确认服务已启动。' };
    render();
  }
}

void load();
