import { describe, expect, it } from 'vitest';
import {
  NEED_SCROLL_MESSAGE,
  evaluateOrderGuard,
  showsConfirmAction,
} from '../../src/content/guard';
import { isScrolledToTop } from '../../src/adapters/deepseek/collect';

/**
 * E2-01：增量顺序守卫。
 * 只测判断函数，不读真实页面；真实 DeepSeek 的 scrollTop 行为仍需用户加载扩展验证。
 */
describe('增量顺序守卫（上滚守卫 + 顶部检测）', () => {
  it('页面渲染少于本地已同步：禁止提交，提示上滚并给重试', () => {
    const decision = evaluateOrderGuard({
      renderedCount: 30,
      syncedCount: 42,
      atTop: true,
    });

    expect(decision.allowed).toBe(false);
    expect(decision.code).toBe('rendered-less-than-synced');
    expect(decision.message).toBe(NEED_SCROLL_MESSAGE);
    expect(decision.message).toBe('请先向上滚动加载更早消息');
    expect(decision.canRetry).toBe(true);
    expect(decision.requiresConfirmation).toBe(false);
  });

  it('未到顶部：增量提交需先到顶或用户确认，确认后放行', () => {
    const blocked = evaluateOrderGuard({
      renderedCount: 42,
      syncedCount: 42,
      atTop: false,
    });
    expect(blocked.allowed).toBe(false);
    expect(blocked.code).toBe('not-at-top');
    expect(blocked.canRetry).toBe(true);
    expect(blocked.requiresConfirmation).toBe(true);

    const confirmed = evaluateOrderGuard({
      renderedCount: 42,
      syncedCount: 42,
      atTop: false,
      confirmedByUser: true,
    });
    expect(confirmed.allowed).toBe(true);
    expect(confirmed.code).toBe('ok');
  });

  it('从未同步过的会话不拦，也不受顶部位置影响', () => {
    const decision = evaluateOrderGuard({
      renderedCount: 2,
      syncedCount: 0,
      atTop: false,
    });
    expect(decision.allowed).toBe(true);
    expect(decision.requiresConfirmation).toBe(false);
  });

  it('已到顶且渲染条数足够时直接放行', () => {
    const decision = evaluateOrderGuard({
      renderedCount: 42,
      syncedCount: 40,
      atTop: true,
    });
    expect(decision.allowed).toBe(true);
  });

  it('scrollTop 在 8px 阈值内算顶部，超过则不算', () => {
    expect(isScrolledToTop(0)).toBe(true);
    expect(isScrolledToTop(8)).toBe(true);
    expect(isScrolledToTop(9)).toBe(false);
    expect(isScrolledToTop(Number.NaN)).toBe(true);
  });

  it('确认标记不能绕过「渲染少于已同步」，只有未到顶部时才提供确认', () => {
    const tooFew = evaluateOrderGuard({
      renderedCount: 30,
      syncedCount: 42,
      atTop: false,
      confirmedByUser: true,
    });
    expect(tooFew.allowed).toBe(false);
    expect(tooFew.code).toBe('rendered-less-than-synced');
    expect(tooFew.requiresConfirmation).toBe(false);

    expect(
      showsConfirmAction({
        mode: 'need-scroll',
        requiresConfirmation: tooFew.requiresConfirmation,
      }),
    ).toBe(false);

    const notAtTop = evaluateOrderGuard({
      renderedCount: 42,
      syncedCount: 42,
      atTop: false,
    });
    expect(
      showsConfirmAction({
        mode: 'need-scroll',
        requiresConfirmation: notAtTop.requiresConfirmation,
      }),
    ).toBe(true);
    expect(showsConfirmAction({ mode: 'success' })).toBe(false);
    expect(showsConfirmAction(null)).toBe(false);
  });
});
