import type { PlatformCode, RawConversation, RawMessage } from '../../shared/types';
import type { PlatformAdapter } from '../types';
import { DEEPSEEK_SELECTORS } from './selectors';
import {
  collectFromDocument,
  isAtConversationTop,
  isConversationPage,
  readConversation,
  readConversationTitle,
} from './collect';

/**
 * DeepSeek 适配器入口（docs/03 3.3：`adapters/deepseek/index.ts`）。
 * 只依赖 DOM，不联网、不写存储。
 */
export class DeepSeekAdapter implements PlatformAdapter {
  readonly platform: PlatformCode = 'deepseek';
  readonly version: string = DEEPSEEK_SELECTORS.version;

  canHandle(url: string): boolean {
    try {
      return new URL(url).hostname === 'chat.deepseek.com';
    } catch {
      return false;
    }
  }

  isConversationPage(doc: Document = document): boolean {
    return isConversationPage(doc);
  }

  readConversation(doc: Document = document): RawConversation {
    return readConversation(doc);
  }

  readMessages(doc: Document = document): RawMessage[] {
    return collectFromDocument(doc).messages;
  }

  hasEarlierMessages(doc: Document = document): boolean {
    return collectFromDocument(doc).earlierUnloaded;
  }

  /**
   * 是否已滚到会话顶部（只读 scrollTop）。
   * 增量提交前用它判断更早消息是否还有机会加载；不改变只读采集。
   */
  isAtTop(doc: Document = document): boolean {
    return isAtConversationTop(doc);
  }

  /** 浮层用：只在需要时读标题，避免每次渲染都扫全页 */
  readTitle(doc: Document = document): string {
    return readConversationTitle(doc);
  }
}

export const deepSeekAdapter = new DeepSeekAdapter();
export { DEEPSEEK_SELECTORS } from './selectors';
export { ADAPTER_VERSION, SELECTOR_TABLE_VERSION } from './selectors';
