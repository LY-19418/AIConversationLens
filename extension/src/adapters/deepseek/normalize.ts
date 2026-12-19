/**
 * RawMessage → SyncMessage（docs/03 4.4.1、2.8.3）。
 *
 * 必填四件套：dom_locator.schema_version / adapter_version / message_index / text_hash。
 * `client_index` 由调用方给定起始值：首次采集从 0 起（去重后连续），增量采集接续本地 last_count。
 */
import type { PlatformCode, RawMessage, SyncMessage } from '../../shared/types';
import { DOM_LOCATOR_SCHEMA_VERSION } from '../../shared/constants';

export interface NormalizeOptions {
  platform: PlatformCode;
  adapterVersion: string;
  collectedAt: string;
  /** 本批第一条的 client_index（增量时接续本地 last_count） */
  startClientIndex?: number;
}

export function normalizeMessage(raw: RawMessage, options: NormalizeOptions, offset: number): SyncMessage {
  const clientIndex = (options.startClientIndex ?? 0) + offset;

  return {
    client_index: clientIndex,
    role: raw.role,
    content: raw.content,
    content_format: raw.contentFormat,
    platform_message_id: raw.platformMessageId,
    message_time: raw.messageTime,
    collected_at: options.collectedAt,
    is_incomplete: raw.isIncomplete,
    dom_locator: {
      schema_version: DOM_LOCATOR_SCHEMA_VERSION,
      platform: options.platform,
      adapter_version: options.adapterVersion,
      message_index: raw.domIndex,
      platform_message_id: raw.platformMessageId,
      ...(raw.cssPath ? { css_path: raw.cssPath } : {}),
      ...(raw.testid ? { testid: raw.testid } : {}),
      text_hash: raw.textHash,
      ...(raw.scrollContainer ? { scroll_container: raw.scrollContainer } : {}),
      collected_at: options.collectedAt,
    },
  };
}

export function normalizeMessages(raw: RawMessage[], options: NormalizeOptions): SyncMessage[] {
  return raw.map((item, index) => normalizeMessage(item, options, index));
}

/**
 * 提交门槛（docs/11 E1-02）：至少 1 条 user + 1 条 assistant。
 * 否则视为「没有可提交的内容」，不写队列。
 */
export function hasBothRoles(messages: readonly { role: string }[]): boolean {
  let hasUser = false;
  let hasAssistant = false;
  for (const message of messages) {
    if (message.role === 'user') hasUser = true;
    if (message.role === 'assistant') hasAssistant = true;
    if (hasUser && hasAssistant) return true;
  }
  return false;
}
