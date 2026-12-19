/**
 * DeepSeek 选择器表，版本化多候选（docs/03 3.3、docs/11 E1-02）。
 *
 * 版本规则：DOM 结构变化 → 升 `ADAPTER_VERSION` 的补丁位（ds-1.0.x），
 * 并在 `CHANGELOG` 里补一行；旧定位失效的判断靠上报的 adapter_version。
 *
 * 重要：ds-1.0.1 已用真实登录页面验证 `.ds-message`、`.ds-markdown` 与用户哈希类
 * `d29f3d7d`；其余字段仍是基于公开页面结构与常见实现的候选列表，未逐项验证。
 * 每个字段都是「候选列表」，按顺序取第一个命中的。
 */

export const ADAPTER_VERSION = 'ds-1.0.1';
export const SELECTOR_TABLE_VERSION = 'ds-1.0.1';
/** 真实 DeepSeek 页面已验证的消息节点层级。 */
export const DEEPSEEK_MESSAGE_SELECTOR = '.ds-message';

export interface SelectorTable {
  readonly version: string;
  readonly changelog: readonly string[];
  /** 会话标题 */
  readonly conversationTitle: readonly string[];
  /** 消息列表容器（只用于取 scroll_container 与判断页面形态） */
  readonly scrollContainer: readonly string[];
  /** 一条消息的外层节点；按顺序命中即停 */
  readonly messageItem: readonly string[];
  /** 明确是用户消息的节点 */
  readonly userMessage: readonly string[];
  /** 明确是 AI 消息的节点 */
  readonly assistantMessage: readonly string[];
  /** 消息正文容器（相对消息节点） */
  readonly messageBody: readonly string[];
  /** 平台消息 ID 所在的属性名 */
  readonly messageIdAttributes: readonly string[];
  /** 时间元素 */
  readonly timeElement: readonly string[];
  /** 思考过程（不采集，BR-2.2 第 1 条） */
  readonly thinkingBlocks: readonly string[];
  /** 头像、操作条、复制按钮等噪声（不进正文） */
  readonly noiseBlocks: readonly string[];
  /** 正在生成中的标志（判断 is_incomplete） */
  readonly generatingIndicators: readonly string[];
  /** 顶部「加载更早」提示（只用于浮层提示，不点击） */
  readonly earlierHint: readonly string[];
}

export const DEEPSEEK_SELECTORS: SelectorTable = {
  version: SELECTOR_TABLE_VERSION,
  changelog: [
    'ds-1.0.0 首版：多候选结构类 + data-testid + 语义属性三级兜底；未在真实账号验证',
    'ds-1.0.1 真实页面验证：消息节点优先 .ds-message；用户用 .d29f3d7d 标记，AI 用 .ds-markdown 结构；取消奇偶角色兜底',
  ],
  conversationTitle: [
    '[data-testid="chat-title"]',
    '[class*="chat-title"]',
    '[class*="conversation-title"]',
    'header h1',
    'header [class*="title"]',
  ],
  scrollContainer: [
    '[data-testid="chat-scroll"]',
    '[class*="chat-scroll"]',
    '[class*="chat-container"]',
    'main',
  ],
  messageItem: [
    // 真实 DeepSeek 页面已验证的消息节点；存在时优先只采这一层，避免父容器吞消息。
    DEEPSEEK_MESSAGE_SELECTOR,
    '[data-testid="chat-message"]',
    '[data-message-role]',
    '[data-role="user"], [data-role="assistant"]',
    '[class*="message-item"]',
    '[class*="chat-message"]',
    'div[class*="_message"]',
  ],
  userMessage: [
    // 真实页面验证：用户消息带 CSS Module 哈希类 d29f3d7d，AI 消息没有。
    '.ds-message.d29f3d7d',
    '[data-message-role="user"]',
    '[data-role="user"]',
    '[data-testid="message-user"]',
    '[class*="message-user"]',
    '[class*="user-message"]',
    '[class*="message"][class*="user"]',
  ],
  assistantMessage: [
    '[data-message-role="assistant"]',
    '[data-role="assistant"]',
    '[data-testid="message-assistant"]',
    '[data-testid="message-ai"]',
    '[class*="message-assistant"]',
    '[class*="assistant-message"]',
    '[class*="message"][class*="assistant"]',
    '[class*="message"][class*="ai"]',
  ],
  messageBody: [
    '.ds-markdown',
    '[data-testid="message-content"]',
    '[class*="markdown"]',
    '[class*="message-content"]',
    '[class*="content"]',
    '[class*="answer"]',
  ],
  messageIdAttributes: ['data-message-id', 'data-msg-id', 'data-id', 'data-turn-id', 'id'],
  timeElement: ['time[datetime]', '[data-timestamp]', '[class*="time"]', 'span[title]'],
  thinkingBlocks: [
    '[data-testid="thinking"]',
    '[class*="thinking"]',
    '[class*="reasoning"]',
    '[class*="chain-of-thought"]',
    'details[class*="think"]',
  ],
  noiseBlocks: [
    'button',
    'svg',
    '[role="button"]',
    '[class*="avatar"]',
    '[class*="toolbar"]',
    '[class*="action"]',
    '[class*="copy"]',
    '[class*="feedback"]',
    '[aria-hidden="true"]',
  ],
  generatingIndicators: [
    '[data-testid="stop-generating"]',
    '[class*="stop-generating"]',
    '[class*="generating"]',
    '[class*="typing"]',
    '[class*="cursor-blink"]',
  ],
  earlierHint: [
    '[data-testid="load-earlier"]',
    '[class*="load-more"]',
    '[class*="earlier"]',
    '[class*="history-tip"]',
  ],
};

/** 通用工具：在 root 内按候选顺序找第一个命中的元素。 */
export function pickFirst(root: ParentNode, candidates: readonly string[]): Element | null {
  for (const selector of candidates) {
    try {
      const found = root.querySelector(selector);
      if (found) return found;
    } catch {
      // 非法选择器不应该让整个采集失败：跳过这一条候选
    }
  }
  return null;
}

export function queryAllSafe(root: ParentNode, selector: string): Element[] {
  try {
    return Array.from(root.querySelectorAll(selector));
  } catch {
    return [];
  }
}

export function matchesAny(element: Element, candidates: readonly string[]): boolean {
  for (const selector of candidates) {
    try {
      if (element.matches(selector)) return true;
    } catch {
      // 同上
    }
  }
  return false;
}

// 消息节点收集统一放在 collect.ts：那里会优先采用已验证的 .ds-message 层级，
// 避免旧的宽候选把聊天父容器也当成一条消息。
