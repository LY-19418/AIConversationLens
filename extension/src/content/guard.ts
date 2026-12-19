/**
 * 增量顺序守卫（上滚守卫 + 顶部检测）。
 *
 * 背景：DeepSeek 只渲染可视区附近的消息，往上滚才加载更早内容。若本地已同步 40 条、
 * 页面此刻只渲染 30 条，直接增量提交会把新消息接在错误的位置。提交前先比较
 * 「页面已渲染条数」与「本地已同步条数」，并在未到顶部时要求用户确认。
 *
 * 只做判断，不读 DOM、不写存储；采集侧负责提供计数，浮层负责展示。
 */

/** 与浮层文案保持一致，测试直接断言这句。 */
export const NEED_SCROLL_MESSAGE = '请先向上滚动加载更早消息';

export type OrderGuardCode = 'ok' | 'rendered-less-than-synced' | 'not-at-top';

export interface OrderGuardInput {
  /** 页面当前已渲染（去重后）的消息条数 */
  renderedCount: number;
  /** 本地游标里已同步（已入队）的条数；0 表示从未同步 */
  syncedCount: number;
  /** 适配器判断是否已滚到会话顶部 */
  atTop: boolean;
  /** 用户明确点过「仍然同步」 */
  confirmedByUser?: boolean;
}

export interface OrderGuardDecision {
  allowed: boolean;
  code: OrderGuardCode;
  message?: string;
  /** 是否提供「重新检查」按钮（滚上去之后点它重试） */
  canRetry: boolean;
  /** 是否提供「仍然同步」按钮（仅未到顶部时可确认放行） */
  requiresConfirmation: boolean;
}

export function evaluateOrderGuard(input: OrderGuardInput): OrderGuardDecision {
  const renderedCount = Math.max(0, Math.trunc(input.renderedCount));
  const syncedCount = Math.max(0, Math.trunc(input.syncedCount));

  // 从未同步过的会话不拦：第一次采集就是当前已渲染的全集
  if (syncedCount === 0) {
    return { allowed: true, code: 'ok', canRetry: false, requiresConfirmation: false };
  }

  if (renderedCount < syncedCount) {
    return {
      allowed: false,
      code: 'rendered-less-than-synced',
      message: NEED_SCROLL_MESSAGE,
      canRetry: true,
      // 条数不足时只能上滚补齐，确认按钮也不能绕过
      requiresConfirmation: false,
    };
  }

  if (!input.atTop && input.confirmedByUser !== true) {
    return {
      allowed: false,
      code: 'not-at-top',
      message: NEED_SCROLL_MESSAGE,
      canRetry: true,
      requiresConfirmation: true,
    };
  }

  return { allowed: true, code: 'ok', canRetry: false, requiresConfirmation: false };
}

/**
 * Popup 是否显示「仍然同步」：只有守卫因「未到顶部但条数足够」拦住时才出现。
 * 浮层与 Popup 共用这一判断，避免两处口径漂移。
 */
export function showsConfirmAction(
  view: { mode: string; requiresConfirmation?: boolean } | null | undefined,
): boolean {
  return view?.mode === 'need-scroll' && view.requiresConfirmation === true;
}
