/**
 * DeepSeek DOM → RawMessage[]（只读当前已渲染内容）。
 *
 * 硬约束（docs/03 3.3、docs/09 §16、BR-2.2/2.3）：
 * - 不触发滚动、不点「加载更多」、不点任何按钮；
 * - 不读输入框草稿、不读登录/支付表单、不读 localStorage/Cookie；
 * - 不采集思考过程、图片与附件内容（图片位写 `[图片]`，附件位写 `[附件]`）；
 * - 不修改页面 DOM（浮层挂在独立 Shadow DOM 宿主上，见 content/overlay.ts）。
 */
import type { ContentFormat, MessageRole, RawConversation, RawMessage } from '../../shared/types';
import { textHashOf } from '../../shared/hash';
import { parsePageTime } from '../../shared/time';
import {
  DEEPSEEK_MESSAGE_SELECTOR,
  matchesAny,
  pickFirst,
  queryAllSafe,
  type SelectorTable,
  DEEPSEEK_SELECTORS,
} from './selectors';

const BLOCK_TAGS = new Set([
  'DIV', 'P', 'SECTION', 'ARTICLE', 'LI', 'UL', 'OL', 'BLOCKQUOTE', 'TR',
  'H1', 'H2', 'H3', 'H4', 'H5', 'H6', 'FIGURE', 'FIGCAPTION', 'DL', 'DT', 'DD', 'HR',
]);

const MARKDOWN_TAGS = new Set(['PRE', 'TABLE', 'UL', 'OL', 'LI', 'STRONG', 'EM', 'A', 'CODE', 'BLOCKQUOTE', 'H1', 'H2', 'H3', 'H4']);

interface SerializeContext {
  table: SelectorTable;
  sawMarkdown: boolean;
}

function detectCodeLanguage(pre: Element, code: Element): string {
  const classNames = `${code.getAttribute('class') ?? ''} ${pre.getAttribute('class') ?? ''}`;
  const match = /language-([a-z0-9+#-]+)/i.exec(classNames);
  if (match) return match[1].toLowerCase();

  // 有些页面把语言名放在代码块上方的小标题里
  const header = pre.previousElementSibling;
  const headerText = header?.textContent?.trim() ?? '';
  if (/^[a-z0-9+#-]{1,20}$/i.test(headerText)) return headerText.toLowerCase();
  return '';
}

function serializeCode(pre: Element): string {
  const code = pre.querySelector('code') ?? pre;
  const language = detectCodeLanguage(pre, code);
  const raw = (code.textContent ?? '').replace(/\r\n?/g, '\n').replace(/\n+$/, '');
  return `\`\`\`${language}\n${raw}\n\`\`\``;
}

function serializeTable(table: Element): string {
  const rows = queryAllSafe(table, 'tr');
  if (rows.length === 0) return (table.textContent ?? '').trim();

  const lines: string[] = [];
  rows.forEach((row, rowIndex) => {
    const cells = Array.from(row.children).filter(
      (cell) => cell.tagName === 'TD' || cell.tagName === 'TH',
    );
    const values = cells.map((cell) => (cell.textContent ?? '').replace(/\s+/g, ' ').trim());
    lines.push(`| ${values.join(' | ')} |`);
    if (rowIndex === 0) lines.push(`| ${values.map(() => '---').join(' | ')} |`);
  });
  return lines.join('\n');
}

function walk(node: Node, out: string[], ctx: SerializeContext, hasBlockOmission: { value: boolean }): void {
  if (node.nodeType === Node.TEXT_NODE) {
    out.push(node.textContent ?? '');
    return;
  }
  if (node.nodeType !== Node.ELEMENT_NODE) return;

  const element = node as Element;

  // DeepSeek 的 .ds-markdown 本身已经是渲染后的 Markdown 容器，
  // 即使只有一个普通段落，也应按 markdown 上报。
  if (element.classList.contains('ds-markdown')) ctx.sawMarkdown = true;

  // 噪声与思考过程整块跳过（BR-2.2）
  if (matchesAny(element, ctx.table.noiseBlocks)) {
    hasBlockOmission.value = true;
    return;
  }
  if (matchesAny(element, ctx.table.thinkingBlocks)) return;

  const tag = element.tagName;

  if (tag === 'IMG') {
    out.push('[图片]');
    return;
  }
  if (tag === 'BR') {
    out.push('\n');
    return;
  }
  if (tag === 'PRE') {
    ctx.sawMarkdown = true;
    out.push(`\n${serializeCode(element)}\n`);
    return;
  }
  if (tag === 'TABLE') {
    ctx.sawMarkdown = true;
    out.push(`\n${serializeTable(element)}\n`);
    return;
  }
  if (tag === 'CODE') {
    ctx.sawMarkdown = true;
    out.push(`\`${(element.textContent ?? '').trim()}\``);
    return;
  }
  if (tag === 'LI') {
    ctx.sawMarkdown = true;
    out.push('\n- ');
    for (const child of Array.from(element.childNodes)) walk(child, out, ctx, hasBlockOmission);
    out.push('\n');
    return;
  }

  if (MARKDOWN_TAGS.has(tag)) ctx.sawMarkdown = true;

  const isBlock = BLOCK_TAGS.has(tag);
  if (isBlock) out.push('\n');
  for (const child of Array.from(element.childNodes)) walk(child, out, ctx, hasBlockOmission);
  if (isBlock) out.push('\n');
}

function normalizeSerialized(text: string): string {
  return text
    .replace(/\r\n?/g, '\n')
    .replace(/[ \t]+\n/g, '\n')
    .replace(/[ \t]{2,}/g, ' ')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

export function serializeNodeContent(body: Element, table: SelectorTable = DEEPSEEK_SELECTORS): {
  text: string;
  format: ContentFormat;
} {
  const out: string[] = [];
  const ctx: SerializeContext = { table, sawMarkdown: false };
  walk(body, out, ctx, { value: false });
  const text = normalizeSerialized(out.join(''));
  return { text, format: ctx.sawMarkdown ? 'markdown' : 'text' };
}

function readAttr(element: Element, names: readonly string[]): string | null {
  for (const name of names) {
    const value = element.getAttribute(name);
    if (value && value.trim().length > 0) return value.trim();
  }
  return null;
}

function validPlatformMessageId(value: string | null): string | null {
  if (!value) return null;
  const trimmed = value.trim();
  if (trimmed.length === 0 || trimmed.length > 191) return null;
  // 只接受像 ID 的值，避免把 class 名、aria 文本当 ID
  if (!/^[A-Za-z0-9_:.-]+$/.test(trimmed)) return null;
  return trimmed;
}

function hasDirectChild(element: Element, selector: string): boolean {
  return Array.from(element.children).some((child) => {
    try {
      return child.matches(selector);
    } catch {
      return false;
    }
  });
}

function detectRole(element: Element, table: SelectorTable): MessageRole | null {
  // 1. 显式角色选择器（真实页面已验证的 .ds-message 结构也在这里命中）
  if (matchesAny(element, table.userMessage)) return 'user';
  if (matchesAny(element, table.assistantMessage)) return 'assistant';

  // 2. 显式角色属性
  const explicit = readAttr(element, ['data-message-role', 'data-role', 'data-author-role', 'data-sender']);
  if (explicit) {
    const lower = explicit.toLowerCase();
    if (lower === 'user' || lower === 'human') return 'user';
    if (lower === 'assistant' || lower === 'ai' || lower === 'bot') return 'assistant';
  }

  // 3. .ds-message 是已验证的真实消息层。AI 回答的直接子元素里有 .ds-markdown；
  //    没有用户哈希、也没有直接 .ds-markdown 的节点无法可靠判断角色，直接跳过，
  //    不再按顺序奇偶猜，也不把深层推荐卡片里的 markdown 当成回答。
  if (element.classList.contains('ds-message')) {
    if (hasDirectChild(element, '.ds-markdown')) return 'assistant';
    return null;
  }

  // 4. 旧页面兼容：往上找 3 层，容器上可能带角色标记
  let ancestor: Element | null = element.parentElement;
  for (let depth = 0; ancestor && depth < 3; depth += 1) {
    const marker = `${ancestor.getAttribute('class') ?? ''} ${ancestor.getAttribute('data-testid') ?? ''} ${ancestor.getAttribute('data-role') ?? ''}`.toLowerCase();
    if (/(^|[\s_-])(assistant|ai-answer|bot)([\s_-]|$)/.test(marker)) return 'assistant';
    if (/(^|[\s_-])(user|human|prompt)([\s_-]|$)/.test(marker)) return 'user';
    ancestor = ancestor.parentElement;
  }

  const own = `${element.getAttribute('class') ?? ''} ${element.getAttribute('data-testid') ?? ''}`.toLowerCase();
  if (/(assistant|ai-answer)/.test(own)) return 'assistant';
  if (/(user|human)/.test(own)) return 'user';

  // 无法可靠判断，不伪装成 user 或 assistant。
  return null;
}

function readMessageTime(element: Element, table: SelectorTable): string | null {
  for (const selector of table.timeElement) {
    const found = pickFirst(element, [selector]);
    if (!found) continue;
    const raw =
      found.getAttribute('datetime') ??
      found.getAttribute('data-timestamp') ??
      found.getAttribute('title') ??
      found.textContent;
    const parsed = parsePageTime(raw);
    if (parsed) return parsed;
  }
  return null;
}

function readMessageId(element: Element, table: SelectorTable): string | null {
  const direct = validPlatformMessageId(readAttr(element, table.messageIdAttributes));
  if (direct) return direct;

  const descendants = table.messageIdAttributes.map((attr) => `[${attr}]`).join(',');
  for (const node of queryAllSafe(element, descendants)) {
    const value = validPlatformMessageId(readAttr(node, table.messageIdAttributes));
    if (value) return value;
  }
  return null;
}

/** 相对路径提示，仅落库给 M1.5 参考（docs/03 2.8.3：css_path 非契约）。 */
function buildCssPath(element: Element, maxDepth = 4): string {
  const parts: string[] = [];
  let current: Element | null = element;
  let depth = 0;

  while (current && depth < maxDepth && current.tagName !== 'BODY' && current.tagName !== 'HTML') {
    let part = current.tagName.toLowerCase();
    const testId = current.getAttribute('data-testid');
    if (testId) {
      part += `[data-testid="${testId.replace(/"/g, '')}"]`;
    } else if (current.id) {
      part += `#${current.id}`;
    } else {
      const classes = (current.getAttribute('class') ?? '')
        .trim()
        .split(/\s+/)
        .filter(Boolean)
        .slice(0, 2);
      if (classes.length > 0) part += `.${classes.join('.')}`;
    }

    const parent: Element | null = current.parentElement;
    if (parent) {
      const sameTag = Array.from(parent.children).filter((child) => child.tagName === current!.tagName);
      if (sameTag.length > 1) part += `:nth-of-type(${sameTag.indexOf(current) + 1})`;
    }

    parts.unshift(part);
    current = parent;
    depth += 1;
  }

  return parts.join(' > ');
}

/** 一条消息的内层正文容器；找不到就用消息节点本身。 */
function resolveBody(element: Element, table: SelectorTable): Element {
  return pickFirst(element, table.messageBody) ?? element;
}

function dedupeNested(nodes: Element[]): Element[] {
  const set = new Set(nodes);
  return nodes.filter((node) => {
    let parent = node.parentElement;
    while (parent) {
      if (set.has(parent)) return false;
      parent = parent.parentElement;
    }
    return true;
  });
}

export interface CollectResult {
  messages: RawMessage[];
  /** 用于浮层提示：顶部是否还有未加载的更早消息 */
  earlierUnloaded: boolean;
}

/** 距顶部多少像素内算「在顶部」，避免 1px 抖动误判。 */
export const SCROLL_TOP_THRESHOLD_PX = 8;

export function isScrolledToTop(scrollTop: number, threshold = SCROLL_TOP_THRESHOLD_PX): boolean {
  if (!Number.isFinite(scrollTop)) return true;
  return scrollTop <= threshold;
}

/**
 * 是否已滚到会话顶部。只读取 scrollTop，不触发滚动（只读采集约束不变）。
 * 找不到可测量的滚动容器时按「在顶部」处理：宁可少拦，也不误拦只读采集。
 */
export function isAtConversationTop(
  doc: Document = document,
  table: SelectorTable = DEEPSEEK_SELECTORS,
): boolean {
  const container = pickFirst(doc, table.scrollContainer);
  const scroller =
    container ??
    (doc.scrollingElement as Element | null) ??
    doc.documentElement;
  if (!scroller) return true;
  const scrollTop = (scroller as { scrollTop?: number }).scrollTop;
  return isScrolledToTop(typeof scrollTop === 'number' ? scrollTop : 0);
}

export function collectFromDocument(
  doc: Document = document,
  table: SelectorTable = DEEPSEEK_SELECTORS,
): CollectResult {
  const rawNodes = dedupeNested(collectMessageNodes(doc, table));
  const messages: RawMessage[] = [];

  rawNodes.forEach((node, index) => {
    // 未知角色不进入消息数组，避免系统提示、推荐卡片被猜成 user/assistant。
    const role = detectRole(node, table);
    if (!role) return;

    const body = resolveBody(node, table);
    const { text, format } = serializeNodeContent(body, table);
    if (text.length === 0) return;

    const testId = node.getAttribute('data-testid') ?? undefined;

    messages.push({
      role,
      content: text,
      contentFormat: format,
      platformMessageId: readMessageId(node, table),
      messageTime: readMessageTime(node, table),
      isIncomplete: pickFirst(node, table.generatingIndicators) !== null,
      domIndex: index,
      cssPath: buildCssPath(node) || undefined,
      testid: testId,
      textHash: textHashOf(text),
    });
  });

  const scrollContainer = pickFirst(doc, table.scrollContainer);
  const scrollSelector = scrollContainer
    ? buildCssPath(scrollContainer, 2)
    : undefined;

  for (const message of messages) {
    if (scrollSelector) message.scrollContainer = scrollSelector;
  }

  const earlierUnloaded = pickFirst(doc, table.earlierHint) !== null;

  return { messages, earlierUnloaded };
}

function sortDocumentOrder(nodes: Element[]): Element[] {
  return nodes.sort((a, b) => {
    const relation = a.compareDocumentPosition(b);
    if (relation & Node.DOCUMENT_POSITION_FOLLOWING) return -1;
    if (relation & Node.DOCUMENT_POSITION_PRECEDING) return 1;
    return 0;
  });
}

/**
 * 收集消息节点。真实 DeepSeek 页面已验证 `.ds-message` 这一层：
 * 存在时只采这一层，避免旧候选把聊天父容器也当成一条消息，
 * 或让父容器在 dedupeNested 里吞掉真正的消息。
 * 没有 `.ds-message` 时才回退到旧候选，兼容其他页面版本。
 */
export function collectMessageNodes(doc: Document, table: SelectorTable = DEEPSEEK_SELECTORS): Element[] {
  const verified = queryAllSafe(doc, DEEPSEEK_MESSAGE_SELECTOR);
  if (verified.length > 0) return sortDocumentOrder(verified);

  const seen = new Set<Element>();
  const nodes: Element[] = [];
  for (const selector of table.messageItem) {
    if (selector === DEEPSEEK_MESSAGE_SELECTOR) continue;
    for (const element of queryAllSafe(doc, selector)) {
      if (seen.has(element)) continue;
      seen.add(element);
      nodes.push(element);
    }
  }
  return sortDocumentOrder(nodes);
}

/** 会话标题：页面标题优先（DeepSeek 会写成「会话名 - DeepSeek」），再退回头部节点。 */
export function readConversationTitle(doc: Document = document, table: SelectorTable = DEEPSEEK_SELECTORS): string {
  const header = pickFirst(doc, table.conversationTitle);
  const headerText = header?.textContent?.trim() ?? '';
  if (headerText.length > 0) return headerText;

  const docTitle = doc.title ?? '';
  const cleaned = docTitle.replace(/\s*[-|]\s*DeepSeek\s*$/i, '').trim();
  return cleaned;
}

/** 会话 ID 从 URL 取；取不到时用路径兜底（保持稳定，避免每次生成新会话）。 */
export function readConversationId(doc: Document = document): string {
  const loc = doc.defaultView?.location ?? (typeof location !== 'undefined' ? location : null);
  const pathname = loc?.pathname ?? '';
  const matches = [
    /\/a\/chat\/s\/([A-Za-z0-9_-]{6,})/,
    /\/chat\/s\/([A-Za-z0-9_-]{6,})/,
    /\/chat\/([A-Za-z0-9_-]{6,})/,
    /\/s\/([A-Za-z0-9_-]{6,})/,
  ];
  for (const pattern of matches) {
    const found = pattern.exec(pathname);
    if (found) return found[1].slice(0, 191);
  }
  const fallback = `path:${pathname || '/'}`;
  return fallback.slice(0, 191);
}

export function readConversation(doc: Document = document, table: SelectorTable = DEEPSEEK_SELECTORS): RawConversation {
  const loc = doc.defaultView?.location ?? (typeof location !== 'undefined' ? location : null);
  return {
    platform: 'deepseek',
    platformConversationId: readConversationId(doc),
    title: readConversationTitle(doc, table),
    url: loc?.href ?? 'https://chat.deepseek.com/',
  };
}

export function isConversationPage(doc: Document = document, table: SelectorTable = DEEPSEEK_SELECTORS): boolean {
  const loc = doc.defaultView?.location ?? (typeof location !== 'undefined' ? location : null);
  const path = loc?.pathname ?? '';
  if (!path.startsWith('/a/chat') && !path.startsWith('/chat') && path !== '/') return false;
  return collectMessageNodes(doc, table).length > 0;
}
