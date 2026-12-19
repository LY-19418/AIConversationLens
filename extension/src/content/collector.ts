/**
 * 一次采集动作的编排（Content Script 侧）：
 * 授权/开关检查 → 读已渲染消息 → 本地去重 → 归一化 → 交 Background。
 * 不联网、不写存储、不读 Token。
 */
import type { DeepSeekAdapter } from '../adapters/deepseek';
import { hasBothRoles, normalizeMessages } from '../adapters/deepseek/normalize';
import { dedupeMessages } from '../shared/dedupe';
import { MSG, type CursorSummary, type MessageResponse, type PublicState, type SubmitMessagesPayload } from '../shared/messages';
import { nowRfc3339 } from '../shared/time';
import type { CollectOutcome } from '../shared/types';
import { DEFAULT_CLIENT_VERSION } from '../shared/constants';
import { evaluateOrderGuard } from './guard';
import type { OverlayView } from './overlay';

export type SendFn = (message: { type: string; payload?: unknown }) => Promise<MessageResponse<unknown>>;

export interface CollectOptions {
  /** 用户点过「仍然同步」：允许在未到顶部时增量提交（渲染条数仍须不少于已同步条数） */
  confirmIncremental?: boolean;
}

export class PageCollector {
  private running = false;

  constructor(
    private readonly adapter: DeepSeekAdapter,
    private readonly send: SendFn,
  ) {}

  get isRunning(): boolean {
    return this.running;
  }

  /** 空闲态展示用的预览：只有已授权且已开启时才读 DOM 计数。 */
  buildIdleView(state: PublicState): OverlayView {
    if (!state.consentGranted) return { mode: 'unauthorized' };
    if (state.paused) return { mode: 'paused' };
    if (!state.collectEnabled) return { mode: 'disabled' };
    if (!this.adapter.isConversationPage()) {
      return { mode: 'not-conversation' };
    }

    const messages = this.adapter.readMessages();
    return {
      mode: 'idle',
      title: this.adapter.readTitle(),
      count: messages.length,
      earlierUnloaded: this.adapter.hasEarlierMessages(),
    };
  }

  async run(onProgress: (view: OverlayView) => void, options: CollectOptions = {}): Promise<OverlayView> {
    if (this.running) return { mode: 'collecting', message: '正在采集中…' };
    this.running = true;

    try {
      const stateResponse = await this.send({ type: MSG.GET_STATE });
      const state = stateResponse.data as PublicState | undefined;
      if (!stateResponse.ok || !state) {
        return { mode: 'failed', message: '扩展暂时不可用，请刷新页面后再试。' };
      }

      if (!state.consentGranted) return { mode: 'unauthorized' };
      if (state.paused) return { mode: 'paused' };
      if (!state.collectEnabled) return { mode: 'disabled' };
      if (!state.tokenConfigured) {
        return { mode: 'failed', message: '还没有填写访问令牌，请先到设置里填写。' };
      }

      onProgress({ mode: 'collecting', progress: { step: '读取页面消息…', done: 0, total: 0 } });

      const raw = this.adapter.readMessages();
      const earlierUnloaded = this.adapter.hasEarlierMessages();
      const conversation = this.adapter.readConversation();

      if (raw.length === 0) {
        return {
          mode: 'no-messages',
          title: conversation.title,
          message: '当前页面没能读取到消息，可能是 DeepSeek 页面更新了。',
        };
      }

      const { kept } = dedupeMessages(raw);
      const collectedAt = nowRfc3339();

      // 上滚守卫：只读比较计数，不滚动、不点按钮；从未同步过的会话直接放行
      const guard = await this.guardBeforeSubmit(
        conversation.platformConversationId,
        kept.length,
        options.confirmIncremental === true,
      );
      if (!guard.allowed) {
        return {
          mode: 'need-scroll',
          title: conversation.title,
          message: guard.decision.message,
          count: kept.length,
          syncedCount: guard.syncedCount,
          earlierUnloaded,
          canRetry: guard.decision.canRetry,
          requiresConfirmation: guard.decision.requiresConfirmation,
        };
      }

      const messages = normalizeMessages(kept, {
        platform: 'deepseek',
        adapterVersion: this.adapter.version,
        collectedAt,
        startClientIndex: 0,
      });

      if (!hasBothRoles(messages)) {
        return {
          mode: 'insufficient',
          title: conversation.title,
          message: '这个会话还没有形成一问一答，先聊两句再采集。',
        };
      }

      onProgress({
        mode: 'collecting',
        title: conversation.title,
        progress: { step: `上传 ${messages.length} 条消息…`, done: 0, total: messages.length },
      });

      const payload: SubmitMessagesPayload = {
        conversation: {
          platform: 'deepseek',
          platform_conversation_id: conversation.platformConversationId,
          title: conversation.title,
          url: conversation.url,
          is_deleted_on_platform: false,
        },
        messages,
        adapterVersion: this.adapter.version,
        clientVersion: DEFAULT_CLIENT_VERSION,
        /** 仅作提示；真正的游标由 Background 读本地存储后填（docs/09 §5） */
        baseSeqNo: -1,
        collectedAt,
      };

      const response = await this.send({ type: MSG.SUBMIT_MESSAGES, payload });
      if (!response.ok || !response.data) {
        return {
          mode: 'failed',
          title: conversation.title,
          message: '同步没有完成，稍后会自动重试。',
        };
      }

      const outcome = response.data as CollectOutcome;
      return this.toView(outcome, conversation.title, earlierUnloaded);
    } finally {
      this.running = false;
    }
  }

  /**
   * 提交前的顺序守卫：读本地游标摘要 + 适配器的 isAtTop，再交给纯函数判断。
   * 游标读不到时按「从未同步」放行：宁可让服务端按 dedupe_key 判重，也不挡住只读采集。
   */
  private async guardBeforeSubmit(
    conversationId: string,
    renderedCount: number,
    confirmedByUser: boolean,
  ): Promise<{
    allowed: boolean;
    syncedCount: number;
    decision: ReturnType<typeof evaluateOrderGuard>;
  }> {
    let syncedCount = 0;
    try {
      const response = await this.send({
        type: MSG.GET_CURSOR,
        payload: { platform: 'deepseek', platformConversationId: conversationId },
      });
      const summary = response.data as CursorSummary | undefined;
      if (response.ok && summary && Number.isFinite(summary.syncedCount)) {
        syncedCount = summary.syncedCount;
      }
    } catch {
      // 游标不可用不阻断采集；服务端仍按 dedupe_key 判重
    }

    const decision = evaluateOrderGuard({
      renderedCount,
      syncedCount,
      atTop: this.adapter.isAtTop(),
      confirmedByUser,
    });

    return { allowed: decision.allowed, syncedCount, decision };
  }

  private toView(outcome: CollectOutcome, title: string, earlierUnloaded: boolean): OverlayView {
    switch (outcome.status) {
      case 'synced':
        return { mode: 'success', title, message: outcome.message };
      case 'partial':
        return { mode: 'partial', title, message: outcome.message };
      case 'failed':
        return { mode: 'failed', title, message: outcome.message };
      case 'error':
        // 队列被暂停（多为令牌不正确）时，把真实原因显示出来，不要退化成通用失败文案
        return { mode: 'failed', title, message: outcome.message };
      case 'unauthorized':
        return { mode: 'unauthorized', title };
      case 'paused':
        return { mode: 'paused', title };
      case 'disabled':
        return { mode: 'disabled', title };
      case 'no-messages':
        return { mode: 'no-messages', title, message: outcome.message };
      case 'insufficient':
        return { mode: 'insufficient', title, message: outcome.message };
      default:
        return {
          mode: 'failed',
          title,
          message: earlierUnloaded
            ? '同步没有完成，更早的消息未加载，可先向上滚动后再试。'
            : '同步没有完成，稍后会自动重试。',
        };
    }
  }
}
