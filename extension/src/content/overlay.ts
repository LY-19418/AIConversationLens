/**
 * 页内浮层（docs/04 8.3）。
 * Shadow DOM 隔离，`all: initial` 重置，不继承页面字体/颜色，不推动页面布局。
 * 只显示状态与按钮，不显示 Token、服务地址或正文内容。
 */

export type OverlayMode =
  | 'idle'
  | 'collecting'
  | 'success'
  | 'partial'
  | 'failed'
  | 'need-scroll'
  | 'unauthorized'
  | 'paused'
  | 'disabled'
  | 'no-messages'
  | 'not-conversation'
  | 'insufficient';

export interface OverlayView {
  mode: OverlayMode;
  title?: string;
  count?: number;
  /** 本地已同步条数（上滚守卫用） */
  syncedCount?: number;
  earlierUnloaded?: boolean;
  message?: string;
  progress?: { step: string; done: number; total: number };
  canRetry?: boolean;
  /** 未到顶部时允许「仍然同步」确认放行 */
  requiresConfirmation?: boolean;
}

export interface OverlayActions {
  onCollect: () => void;
  onRetry: () => void;
  /** 未到顶部时的明确确认：本次先同步已渲染的消息 */
  onSyncAnyway: () => void;
  onOpenOptions: () => void;
  onOpenOnboarding: () => void;
  onOpenWeb: () => void;
  onOpenDeepSeek: () => void;
  onOpenFeedback: () => void;
  onResume: () => void;
  onDismissForPage: () => void;
}

const STYLE = `
:host {
  all: initial;
}
* { box-sizing: border-box; }
.acl-root {
  position: fixed;
  right: 24px;
  bottom: 96px;
  z-index: 2147483647;
  font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", "PingFang SC",
    "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans SC", sans-serif;
  font-size: 13px;
  line-height: 20px;
  color: #0F172A;
  text-align: left;
}
.acl-pill {
  display: inline-flex;
  align-items: center;
  gap: 6px;
  height: 40px;
  padding: 0 14px;
  border-radius: 999px;
  background: #FFFFFF;
  border: 1px solid #E2E8F0;
  box-shadow: 0 12px 32px rgba(15,23,42,.14);
  cursor: pointer;
  user-select: none;
  transition: background-color 160ms ease;
}
.acl-pill:hover { background: #F2F5FF; }
.acl-pill:focus-visible { outline: none; box-shadow: 0 0 0 3px rgba(76,110,245,.28); }
.acl-dot {
  width: 6px;
  height: 6px;
  border-radius: 50%;
  background: #94A3B8;
  flex: none;
}
.acl-root[data-mode="collecting"] .acl-dot { background: #4C6EF5; animation: acl-pulse 1.4s ease-in-out infinite; }
.acl-root[data-mode="failed"] .acl-dot,
.acl-root[data-mode="no-messages"] .acl-dot { background: #C92A2A; }
.acl-root[data-mode="success"] .acl-dot { background: #0E7C5A; }
.acl-root[data-mode="partial"] .acl-dot,
.acl-root[data-mode="need-scroll"] .acl-dot { background: #B45309; }
@keyframes acl-pulse { 0%,100% { opacity: 1; } 50% { opacity: .35; } }
@media (prefers-reduced-motion: reduce) {
  .acl-dot { animation: none !important; }
  .acl-pill { transition: none; }
}
.acl-pill-label { font-size: 13px; font-weight: 500; }

.acl-panel {
  width: 320px;
  max-height: 420px;
  margin-top: 8px;
  background: #FFFFFF;
  border: 1px solid #E2E8F0;
  border-radius: 12px;
  box-shadow: 0 12px 32px rgba(15,23,42,.14);
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.acl-panel[hidden] { display: none; }
.acl-head {
  display: flex;
  align-items: center;
  gap: 8px;
  height: 40px;
  padding: 0 8px 0 12px;
  border-bottom: 1px solid #EEF2F6;
}
.acl-brand { font-size: 13px; font-weight: 600; color: #263C8F; flex: 1; }
.acl-icon {
  all: unset;
  width: 24px;
  height: 24px;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  border-radius: 6px;
  color: #64748B;
  cursor: pointer;
  font-size: 14px;
}
.acl-icon:hover { background: #F1F5F9; }
.acl-icon:focus-visible { outline: none; box-shadow: 0 0 0 3px rgba(76,110,245,.28); }
.acl-body { padding: 12px; display: flex; flex-direction: column; gap: 8px; overflow: auto; }
.acl-title { font-size: 13px; font-weight: 600; margin: 0; word-break: break-word; display: -webkit-box; -webkit-line-clamp: 2; -webkit-box-orient: vertical; overflow: hidden; }
.acl-range { font-size: 12px; color: #475569; margin: 0; }
.acl-warn { font-size: 12px; color: #B45309; background: #FEF4E6; border-radius: 6px; padding: 4px 8px; margin: 0; }
.acl-warn[hidden] { display: none; }
.acl-primary {
  all: unset;
  display: block;
  width: 100%;
  height: 36px;
  text-align: center;
  border-radius: 8px;
  background: #3B5BDB;
  color: #FFFFFF;
  font-size: 13px;
  font-weight: 500;
  cursor: pointer;
}
.acl-primary:hover { background: #2F49B0; }
.acl-primary:focus-visible { outline: none; box-shadow: 0 0 0 3px rgba(76,110,245,.28); }
.acl-primary[disabled] { background: #C7D3FF; cursor: default; }
.acl-secondary {
  all: unset;
  display: inline-block;
  height: 32px;
  line-height: 32px;
  padding: 0 12px;
  border-radius: 8px;
  border: 1px solid #CBD5E1;
  color: #334155;
  font-size: 12px;
  cursor: pointer;
}
.acl-secondary:hover { background: #F8FAFC; }
.acl-secondary:focus-visible { outline: none; box-shadow: 0 0 0 3px rgba(76,110,245,.28); }
.acl-link {
  all: unset;
  font-size: 12px;
  color: #64748B;
  cursor: pointer;
  text-decoration: underline;
  text-underline-offset: 2px;
  align-self: flex-start;
}
.acl-link:focus-visible { outline: none; box-shadow: 0 0 0 3px rgba(76,110,245,.28); border-radius: 4px; }
.acl-result { font-size: 12px; margin: 0; word-break: break-word; }
.acl-result[data-tone="ok"] { color: #0E7C5A; }
.acl-result[data-tone="warn"] { color: #B45309; }
.acl-result[data-tone="error"] { color: #C92A2A; }
.acl-result[data-tone="info"] { color: #475569; }
.acl-progress { height: 4px; border-radius: 999px; background: #EEF2F6; overflow: hidden; }
.acl-progress[hidden] { display: none; }
.acl-bar { height: 100%; width: 0%; background: #4C6EF5; transition: width 160ms ease; }
.acl-row { display: flex; gap: 8px; align-items: center; flex-wrap: wrap; }
.acl-footer { padding: 0 12px 12px; display: flex; flex-direction: column; gap: 8px; }
.acl-footer[hidden] { display: none; }
.acl-sr { position: absolute; width: 1px; height: 1px; overflow: hidden; clip: rect(0 0 0 0); white-space: nowrap; }
`;

export class OverlayController {
  private host: HTMLElement;
  private shadow: ShadowRoot;
  private root!: HTMLElement;
  private panel!: HTMLElement;
  private pill!: HTMLElement;
  private body!: HTMLElement;
  private footer!: HTMLElement;
  private live!: HTMLElement;
  private view: OverlayView = { mode: 'idle' };
  private expanded = false;
  private dismissed = false;
  private autoCollapseTimer: number | null = null;

  constructor(private readonly actions: OverlayActions) {
    this.host = document.createElement('div');
    this.host.id = 'acl-overlay-host';
    this.host.style.cssText = 'all: initial; position: fixed; inset: auto 0 0 auto; width: 0; height: 0; z-index: 2147483647;';
    this.shadow = this.host.attachShadow({ mode: 'open' });
    this.render();
    document.documentElement.appendChild(this.host);
  }

  get isExpanded(): boolean {
    return this.expanded;
  }

  private render(): void {
    const style = document.createElement('style');
    style.textContent = STYLE;

    const root = document.createElement('div');
    root.className = 'acl-root';
    root.dataset.mode = this.view.mode;

    const pill = document.createElement('div');
    pill.className = 'acl-pill';
    pill.setAttribute('role', 'button');
    pill.setAttribute('tabindex', '0');
    pill.setAttribute('aria-expanded', 'false');
    pill.innerHTML = '<span class="acl-dot"></span><span class="acl-pill-label">采集</span>';
    pill.addEventListener('click', () => this.setExpanded(!this.expanded));
    pill.addEventListener('keydown', (event) => {
      if (event.key === 'Enter' || event.key === ' ') {
        event.preventDefault();
        this.setExpanded(!this.expanded);
      }
    });

    const panel = document.createElement('section');
    panel.className = 'acl-panel';
    panel.hidden = true;
    panel.setAttribute('role', 'dialog');
    panel.setAttribute('aria-label', 'AI Conversation Lens 采集');

    const head = document.createElement('div');
    head.className = 'acl-head';
    const brand = document.createElement('span');
    brand.className = 'acl-brand';
    brand.textContent = '◉ Lens 采集';
    const collapse = document.createElement('button');
    collapse.className = 'acl-icon';
    collapse.type = 'button';
    collapse.title = '收起';
    collapse.setAttribute('aria-label', '收起');
    collapse.textContent = '—';
    collapse.addEventListener('click', () => this.setExpanded(false));
    const close = document.createElement('button');
    close.className = 'acl-icon';
    close.type = 'button';
    close.title = '关闭本次提示';
    close.setAttribute('aria-label', '关闭');
    close.textContent = '✕';
    close.addEventListener('click', () => {
      this.dismissed = true;
      this.setExpanded(false);
    });
    head.append(brand, collapse, close);

    const body = document.createElement('div');
    body.className = 'acl-body';
    const footer = document.createElement('div');
    footer.className = 'acl-footer';

    const live = document.createElement('p');
    live.className = 'acl-sr';
    live.setAttribute('aria-live', 'polite');

    panel.append(head, body, footer, live);
    root.append(pill, panel);
    this.shadow.replaceChildren(style, root);

    this.root = root;
    this.panel = panel;
    this.pill = pill;
    this.body = body;
    this.footer = footer;
    this.live = live;

    this.shadow.addEventListener('keydown', (event) => {
      if ((event as KeyboardEvent).key === 'Escape' && this.expanded) {
        event.stopPropagation();
        this.setExpanded(false);
      }
    });

    this.paintContent();
  }

  setView(view: OverlayView): void {
    this.view = view;
    this.root.dataset.mode = view.mode;
    this.paintContent();

    if (view.mode === 'success' || view.mode === 'insufficient') {
      if (this.autoCollapseTimer != null) window.clearTimeout(this.autoCollapseTimer);
      this.autoCollapseTimer = window.setTimeout(() => {
        this.setExpanded(false);
      }, 8000);
    }
    if (view.mode === 'failed' || view.mode === 'partial' || view.mode === 'no-messages' || view.mode === 'need-scroll') {
      this.setExpanded(true);
    }
  }

  /** 首次在某会话出现时自动展开一次（docs/04 8.3.1），由 content/index 决定是否调用。 */
  expandOnce(): void {
    if (this.dismissed) return;
    this.setExpanded(true);
  }

  setExpanded(expanded: boolean): void {
    if (expanded && this.dismissed) return;
    this.expanded = expanded;
    this.panel.hidden = !expanded;
    this.pill.setAttribute('aria-expanded', String(expanded));
    if (expanded) this.paintContent();
  }

  private announce(text: string): void {
    this.live.textContent = text;
  }

  private button(label: string, onClick: () => void, kind: 'primary' | 'secondary' = 'primary'): HTMLButtonElement {
    const button = document.createElement('button');
    button.type = 'button';
    button.className = kind === 'primary' ? 'acl-primary' : 'acl-secondary';
    button.textContent = label;
    button.addEventListener('click', onClick);
    return button;
  }

  private paintContent(): void {
    const view = this.view;
    const body = this.body;
    const footer = this.footer;
    body.replaceChildren();
    footer.replaceChildren();
    footer.hidden = true;

    const title = document.createElement('p');
    title.className = 'acl-title';
    title.textContent = view.title && view.title.trim().length > 0 ? view.title : '当前会话';

    const range = document.createElement('p');
    range.className = 'acl-range';

    if (view.mode === 'idle') {
      range.textContent =
        view.count && view.count > 0
          ? `将同步约 ${view.count} 条消息（当前页已加载）`
          : '读取当前页已加载的消息';
      body.append(title, range);
      if (view.earlierUnloaded) body.append(this.warnLine('更早的消息未加载，请先向上滚动'));
      const collect = this.button('采集当前会话', () => this.actions.onCollect());
      body.append(collect);
      body.append(this.dismissLink());
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'unauthorized') {
      range.textContent = '先同意采集规则才能读取这个页面。';
      body.append(title, range);
      body.append(this.button('去开启', () => this.actions.onOpenOnboarding()));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'paused') {
      range.textContent = '采集已暂停，恢复后才能同步。';
      body.append(title, range);
      body.append(this.button('恢复采集', () => this.actions.onResume()));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'disabled') {
      range.textContent = '还没有开启 DeepSeek 采集。';
      body.append(title, range);
      body.append(this.button('去开启采集', () => this.actions.onOpenOptions()));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'collecting') {
      range.textContent = view.progress?.step ?? '读取页面消息…';
      body.append(title, range);
      const progress = document.createElement('div');
      progress.className = 'acl-progress';
      progress.setAttribute('role', 'progressbar');
      const total = view.progress?.total ?? 0;
      const done = view.progress?.done ?? 0;
      progress.setAttribute('aria-valuemin', '0');
      progress.setAttribute('aria-valuemax', String(Math.max(total, 0)));
      progress.setAttribute('aria-valuenow', String(done));
      const bar = document.createElement('div');
      bar.className = 'acl-bar';
      bar.style.width = total > 0 ? `${Math.min(100, Math.round((done / total) * 100))}%` : '30%';
      progress.append(bar);
      body.append(progress);
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'need-scroll') {
      range.textContent =
        view.count != null && view.syncedCount != null
          ? `页面已加载 ${view.count} 条，本地已同步 ${view.syncedCount} 条`
          : '更早的消息还没加载完。';
      range.dataset.tone = 'warn';
      body.append(title, range);
      body.append(this.warnLine(view.message ?? '请先向上滚动加载更早消息'));
      body.append(this.button('重新检查', () => this.actions.onRetry()));
      if (view.requiresConfirmation) {
        body.append(this.button('仍然同步', () => this.actions.onSyncAnyway(), 'secondary'));
      }
      this.announce(`${range.textContent}。${view.message ?? '请先向上滚动加载更早消息'}`);
      return;
    }

    if (view.mode === 'success') {
      range.textContent = view.message ?? '已同步。';
      range.dataset.tone = 'ok';
      body.append(title, range);
      footer.hidden = false;
      footer.append(this.button('打开问题索引', () => this.actions.onOpenWeb()));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'partial') {
      range.textContent = view.message ?? '部分消息未同步。';
      range.dataset.tone = 'warn';
      body.append(title, range);
      body.append(this.button('重试失败项', () => this.actions.onRetry()));
      body.append(this.button('打开设置', () => this.actions.onOpenOptions(), 'secondary'));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'failed') {
      range.textContent = view.message ?? '同步没有完成，稍后自动重试。';
      range.dataset.tone = 'error';
      body.append(title, range);
      body.append(this.button('重试', () => this.actions.onRetry()));
      body.append(this.button('打开设置', () => this.actions.onOpenOptions(), 'secondary'));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'no-messages') {
      range.textContent =
        view.message ?? '当前页面没能读取到消息，可能是 DeepSeek 页面更新了。';
      range.dataset.tone = 'error';
      body.append(title, range);
      body.append(this.button('反馈问题', () => this.actions.onOpenFeedback()));
      this.announce(range.textContent);
      return;
    }

    if (view.mode === 'not-conversation') {
      range.textContent = '当前页面不是 DeepSeek 对话，打开一个对话再采集。';
      body.append(title, range);
      body.append(this.button('打开 DeepSeek', () => this.actions.onOpenDeepSeek(), 'secondary'));
      this.announce(range.textContent);
      return;
    }

    // insufficient
    range.textContent = view.message ?? '这个会话还没有形成一问一答，先聊两句再采集。';
    body.append(title, range);
    body.append(this.dismissLink());
    this.announce(range.textContent);
  }

  private warnLine(text: string): HTMLElement {
    const warn = document.createElement('p');
    warn.className = 'acl-warn';
    warn.textContent = `⚠ ${text}`;
    return warn;
  }

  private dismissLink(): HTMLElement {
    const link = document.createElement('button');
    link.type = 'button';
    link.className = 'acl-link';
    link.textContent = '本页不再提示';
    link.title = '只隐藏本次，不影响采集设置';
    link.addEventListener('click', () => {
      this.actions.onDismissForPage();
      this.dismissed = true;
      this.setExpanded(false);
    });
    return link;
  }

  destroy(): void {
    if (this.autoCollapseTimer != null) window.clearTimeout(this.autoCollapseTimer);
    this.host.remove();
  }
}
