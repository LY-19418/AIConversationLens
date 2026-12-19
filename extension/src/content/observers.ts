/**
 * MutationObserver 感知新消息（自动采集用，docs/03 3.3）。
 * 只观察聊天区域的结构变化，**不触发滚动、不点任何按钮**；
 * 连续变化时按「停止变化 2 秒」合并成一次采集（docs/04 8.2）。
 */
export class AutoCollectObserver {
  private observer: MutationObserver | null = null;
  private timer: number | null = null;
  private enabled = false;

  constructor(
    private readonly onIdle: () => void,
    private readonly debounceMs = 2000,
  ) {}

  setEnabled(enabled: boolean): void {
    this.enabled = enabled;
    if (!enabled) {
      this.stop();
      return;
    }
    this.start();
  }

  private start(): void {
    if (this.observer) return;
    const target = document.body;
    if (!target) return;

    this.observer = new MutationObserver((mutations) => {
      if (!this.enabled) return;
      const relevant = mutations.some((mutation) => {
        const node = mutation.target as Node | null;
        const host = node && node.nodeType === Node.ELEMENT_NODE ? (node as Element) : node?.parentElement;
        // 忽略浮层自身引起的变更
        return !(host && host.closest('#acl-overlay-host'));
      });
      if (!relevant) return;
      if (this.timer != null) window.clearTimeout(this.timer);
      this.timer = window.setTimeout(() => {
        this.timer = null;
        if (this.enabled) this.onIdle();
      }, this.debounceMs);
    });

    this.observer.observe(target, { childList: true, subtree: true, characterData: true });
  }

  stop(): void {
    this.observer?.disconnect();
    this.observer = null;
    if (this.timer != null) {
      window.clearTimeout(this.timer);
      this.timer = null;
    }
  }
}
