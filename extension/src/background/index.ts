/**
 * Service Worker 入口：消息路由 + 队列调度（docs/03 3.3）。
 * 这是扩展里唯一允许持有 Token、唯一允许 fetch 后端的地方。
 */
import { ADAPTER_VERSION } from '../adapters/deepseek/selectors';
import { MSG, type CursorSummary, type MessageResponse, type PublicState, type QueueStatus, type SubmitMessagesPayload, type TestConnectionResult } from '../shared/messages';
import { clearAllCursors, isConsentGranted, readCursor, readSettings, readStats, writeQueuePause, writeSettings } from '../shared/storage';
import { clearAllRecords } from '../shared/idb';
import { hasToken, resetTokenCache } from '../shared/tokenStore';
import type { CollectOutcome, PlatformCode } from '../shared/types';
import { ALARM_FLUSH, ALARM_FLUSH_SOON } from '../shared/constants';
import { checkHealth } from './api';
import { ensurePeriodicAlarm } from './alarms';
import { submitCollected } from './pipeline';
import { flushQueue, queueSnapshot } from './queue';

async function buildPublicState(): Promise<PublicState> {
  const [settings, consentGranted, tokenConfigured, snapshot, stats] = await Promise.all([
    readSettings(),
    isConsentGranted(),
    hasToken(),
    queueSnapshot(),
    readStats(),
  ]);

  return {
    consentGranted,
    collectEnabled: settings.collectEnabled.deepseek === true,
    autoCollect: settings.autoCollect,
    paused: settings.paused,
    tokenConfigured,
    serverUrl: settings.serverUrl,
    webUrl: settings.webUrl,
    providerName: settings.providerName,
    adapterVersion: ADAPTER_VERSION,
    queuePending: snapshot.pending + snapshot.inflight,
    queueFailed: snapshot.failed + snapshot.pausedFailed,
    lastOutcome: stats.lastOutcome,
  };
}

async function handleMessage(message: unknown): Promise<MessageResponse<unknown>> {
  if (typeof message !== 'object' || message === null) {
    return { ok: false, error: 'BAD_MESSAGE' };
  }
  const type = (message as { type?: string }).type;
  const payload = (message as { payload?: unknown }).payload;

  switch (type) {
    case MSG.GET_STATE:
      return { ok: true, data: await buildPublicState() };

    case MSG.GET_CURSOR: {
      // 只读本地游标；Content 用它做上滚守卫，不涉及 Token 与网络
      const query = payload as { platform?: PlatformCode; platformConversationId?: string } | undefined;
      if (!query?.platform || !query.platformConversationId) {
        return { ok: false, error: 'BAD_PAYLOAD' };
      }
      const cursor = await readCursor(query.platform, query.platformConversationId);
      const summary: CursorSummary = {
        syncedCount: cursor.lastCount,
        maxSeqNo: cursor.maxSeqNo,
        lastCollectedAt: cursor.lastCollectedAt,
        lastConflictAt: cursor.lastConflictAt ?? null,
        conflictCount: cursor.conflictCount ?? 0,
      };
      return { ok: true, data: summary };
    }

    case MSG.SUBMIT_MESSAGES: {
      const outcome = await submitCollected(payload as SubmitMessagesPayload);
      return { ok: true, data: outcome };
    }

    case MSG.FLUSH_QUEUE: {
      // 用户主动重试：先解除「鉴权失败导致的暂停」，再补传
      await writeQueuePause({ paused: false, reason: null, at: null });
      const summary = await flushQueue({ retryPausedFailed: true });
      return { ok: true, data: summary };
    }

    case MSG.QUEUE_STATUS: {
      const snapshot = await queueSnapshot();
      const status: QueueStatus = snapshot;
      return { ok: true, data: status };
    }

    case MSG.TEST_CONNECTION: {
      const result: TestConnectionResult = await checkHealth();
      return { ok: true, data: result };
    }

    case MSG.CLEAR_LOCAL_DATA: {
      const batches = await clearAllRecords();
      const cursors = await clearAllCursors();
      await writeQueuePause({ paused: false, reason: null, at: null });
      return { ok: true, data: { batches, cursors } };
    }

    case MSG.SETTINGS_CHANGED: {
      await ensurePeriodicAlarm();
      // 设置页刚写了新令牌：Service Worker 里缓存的是旧值，必须丢掉再补传
      resetTokenCache();
      // 改了设置（多半是刚补上/改了令牌）→ 解除队列暂停并补传
      await writeQueuePause({ paused: false, reason: null, at: null });
      void flushQueue({ retryPausedFailed: false });
      return { ok: true, data: await buildPublicState() };
    }

    case MSG.SET_PAUSED: {
      const paused = Boolean((payload as { paused?: boolean } | undefined)?.paused);
      await writeSettings({ paused });
      return { ok: true, data: await buildPublicState() };
    }

    case MSG.OPEN_PAGE: {
      const target = (payload as { target?: string } | undefined)?.target;
      const settings = await readSettings();
      if (target === 'onboarding') {
        await chrome.tabs.create({ url: chrome.runtime.getURL('onboarding.html') });
      } else if (target === 'web') {
        await chrome.tabs.create({ url: settings.webUrl });
      } else if (target === 'deepseek') {
        await chrome.tabs.create({ url: 'https://chat.deepseek.com/' });
      } else if (target === 'feedback' || target === 'options') {
        await chrome.runtime.openOptionsPage();
      }
      return { ok: true };
    }

    default:
      return { ok: false, error: 'UNKNOWN_MESSAGE' };
  }
}

chrome.runtime.onMessage.addListener(
  (message: unknown, _sender: chrome.runtime.MessageSender, sendResponse: (response: unknown) => void) => {
    handleMessage(message)
      .then((response) => sendResponse(response))
      .catch((error: unknown) => {
        const message = error instanceof Error ? error.message : 'UNEXPECTED';
        sendResponse({ ok: false, error: message } satisfies MessageResponse<CollectOutcome>);
      });
    return true;
  },
);

chrome.runtime.onInstalled.addListener((details) => {
  void (async () => {
    await ensurePeriodicAlarm();
    if (details.reason === 'install') {
      await chrome.tabs.create({ url: chrome.runtime.getURL('onboarding.html') });
    }
    // 扩展更新/重载后，上次「令牌不正确」留下的暂停自动放开，再试一次
    await writeQueuePause({ paused: false, reason: null, at: null });
    await flushQueue({ retryPausedFailed: true });
  })();
});

chrome.runtime.onStartup.addListener(() => {
  void (async () => {
    await ensurePeriodicAlarm();
    await writeQueuePause({ paused: false, reason: null, at: null });
    await flushQueue({ retryPausedFailed: true });
  })();
});

chrome.alarms.onAlarm.addListener((alarm) => {
  if (alarm.name !== ALARM_FLUSH && alarm.name !== ALARM_FLUSH_SOON) return;
  void flushQueue({ retryPausedFailed: false });
});

// SW 每次被唤醒都确保周期闹钟在（Chrome 可能把 alarms 一起清掉）
void ensurePeriodicAlarm();
