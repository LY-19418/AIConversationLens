/**
 * 平台适配器接口（docs/03 3.3）。M1 只实现 DeepSeek，豆包/Kimi 只保留接口。
 * 适配器只读当前页面已渲染内容，不联网、不写页面、不接触任何存储。
 */
import type { PlatformCode, RawConversation, RawMessage } from '../shared/types';

export interface PlatformAdapter {
  readonly platform: PlatformCode;
  /** 选择器表版本，随请求上报（docs/09 §15） */
  readonly version: string;
  canHandle(url: string): boolean;
  /** 当前页是否是可采集的会话页（有消息节点） */
  isConversationPage(doc?: Document): boolean;
  readConversation(doc?: Document): RawConversation;
  /** 只读当前已渲染消息，按 DOM 顺序；不触发滚动、不点「加载更多」 */
  readMessages(doc?: Document): RawMessage[];
  /** 顶部是否还有未加载的更早消息（只用于浮层提示） */
  hasEarlierMessages(doc?: Document): boolean;
  /** 是否已滚到会话顶部；增量提交前用于顺序守卫（只读，不触发滚动） */
  isAtTop(doc?: Document): boolean;
}
