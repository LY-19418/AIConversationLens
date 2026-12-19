/**
 * Content Script 入口（docs/03 3.3）。
 *
 * 职责：显示浮层、在用户点击时读取**当前已渲染**消息、交给 Background。
 * 不持有 Token、不发网络请求、不读写页面 localStorage / Cookie。
 */
import { deepSeekAdapter } from '../adapters/deepseek';
import { MSG, type MessageResponse, type OpenPageTarget, type PageSummary, type PublicState } from '../shared/messages';
import { STORAGE_KEYS } from '../shared/storage';
import { PageCollector, type CollectOptions, type SendFn } from './collector';
import { AutoCollectObserver } from './observers';
import { OverlayController, type OverlayView } from './overlay';

const GUARD = '__aclContentLoaded';

type ContentWindow = Window & { [GUARD]?: boolean };

function send(message: { type: string; payload?: unknown }): Promise<MessageResponse<unknown>> {
  return new Promise((resolve) => {
    try {
      chrome.runtime.sendMessage(message, (response: MessageResponse<unknown> | undefined) => {
        if (chrome.runtime.lastError) {
          resolve({ ok: false, error: chrome.runtime.lastError.message ?? 'RUNTIME_ERROR' });
          return;
        }
        resolve(response ?? { ok: false, error: 'NO_RESPONSE' });
      });
    } catch (error) {
      resolve({ ok: false, error: error instanceof Error ? error.message : 'RUNTIME_ERROR' });
    }
  });
}

const openPage = (target: OpenPageTarget): void => {
  void send({ type: MSG.OPEN_PAGE, payload: { target } });
};

function boot(): void {
  const sendFn: SendFn = send;
  const collector = new PageCollector(deepSeekAdapter, sendFn);

  let currentState: PublicState | null = null;
  let expandedOnce = false;
  let refreshing = false;
  /** 上滚守卫拦住后暂停自动采集，等用户滚动或手动重试，避免反复弹同一提示 */
  let guardBlocked = false;

  const overlay = new OverlayController({
    onCollect: () => void runCollect(),
    onRetry: () => void retryWithFlush(),
    onSyncAnyway: () => void runCollect({ confirmIncremental: true }),
    onOpenOptions: () => openPage('options'),
    onOpenOnboarding: () => openPage('onboarding'),
    onOpenWeb: () => openPage('web'),
    onOpenDeepSeek: () => openPage('deepseek'),
    onOpenFeedback: () => openPage('feedback'),
    onResume: () => {
      void send({ type: MSG.SET_PAUSED, payload: { paused: false } }).then(() => refresh());
    },
    onDismissForPage: () => {
      // 只隐藏本次（内存），不写页面存储、不改变采集开关（docs/04 8.3.2）
    },
  });

  const observer = new AutoCollectObserver(() => {
    if (collector.isRunning) return;
    if (guardBlocked) return;
    void runCollect();
  });

  async function refresh(): Promise<void> {
    if (refreshing) return;
    refreshing = true;
    try {
      const response = await send({ type: MSG.GET_STATE });
      const state = response.data as PublicState | undefined;
      if (!response.ok || !state) return;
      currentState = state;

      const view = collector.buildIdleView(state);
      overlay.setView(view);

      if (!expandedOnce && view.mode === 'idle') {
        expandedOnce = true;
        overlay.expandOnce();
      }

      observer.setEnabled(
        state.autoCollect && state.consentGranted && state.collectEnabled && !state.paused,
      );
    } finally {
      refreshing = false;
    }
  }

  /**
   * 用户点「重试」：先补传已入队但失败的批次（会解除鉴权暂停），再按需重新采集。
   * 只重新采集会绕开 paused 的队列，出现「点了重试还是失败」。
   */
  async function retryWithFlush(): Promise<void> {
    await send({ type: MSG.FLUSH_QUEUE });
    await runCollect();
  }

  async function runCollect(options: CollectOptions = {}): Promise<OverlayView> {
    if (collector.isRunning) return { mode: 'collecting', message: '正在采集中…' };
    overlay.setView({
      mode: 'collecting',
      title: currentState && currentState.consentGranted ? deepSeekAdapter.readTitle() : undefined,
      progress: { step: '读取页面消息…', done: 0, total: 0 },
    });
    const view: OverlayView = await collector.run((progress) => overlay.setView(progress), options);
    guardBlocked = view.mode === 'need-scroll';
    overlay.setView(view);
    return view;
  }

  chrome.runtime.onMessage.addListener(
    (message: unknown, _sender, sendResponse: (response: unknown) => void) => {
      const type = (message as { type?: string } | null)?.type;
      if (type === MSG.RUN_COLLECT) {
        // Popup 可带 confirmIncremental：仅在守卫提示「未到顶部但条数足够」时使用
        const request = message as { payload?: { confirmIncremental?: boolean } } | null;
        void runCollect({ confirmIncremental: request?.payload?.confirmIncremental === true }).then(
          (view) => sendResponse({ ok: true, data: view }),
        );
        return true;
      }
      if (type === MSG.GET_PAGE_SUMMARY) {
        const state = currentState;
        const readable = Boolean(
          state && state.consentGranted && state.collectEnabled && !state.paused,
        );
        const summary: PageSummary = {
          isDeepSeek: deepSeekAdapter.canHandle(location.href),
          readable,
          title: readable ? deepSeekAdapter.readTitle() : '',
          count: readable ? deepSeekAdapter.readMessages().length : 0,
        };
        sendResponse({ ok: true, data: summary });
        return false;
      }
      if (type === MSG.STATE_CHANGED) {
        void refresh();
        sendResponse({ ok: true });
        return false;
      }
      return false;
    },
  );

  chrome.storage.onChanged.addListener((changes, areaName) => {
    if (areaName !== 'local') return;
    if (STORAGE_KEYS.settings in changes || STORAGE_KEYS.consent in changes) {
      void refresh();
    }
  });

  window.addEventListener('popstate', () => {
    expandedOnce = false;
    void refresh();
  });

  // 用户一旦滚动（多半是在加载更早消息），解除上滚守卫对自动采集的暂停
  window.addEventListener(
    'scroll',
    () => {
      if (!guardBlocked) return;
      guardBlocked = false;
    },
    { capture: true, passive: true },
  );

  void refresh();
}

if (!(window as ContentWindow)[GUARD]) {
  (window as ContentWindow)[GUARD] = true;
  boot();
}
