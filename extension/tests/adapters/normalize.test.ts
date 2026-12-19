import { describe, expect, it } from 'vitest';
import { hasBothRoles, normalizeMessages } from '../../src/adapters/deepseek/normalize';
import type { RawMessage } from '../../src/shared/types';

function raw(overrides: Partial<RawMessage> = {}): RawMessage {
  return {
    role: 'user',
    content: '问题',
    contentFormat: 'markdown',
    platformMessageId: 'm-1',
    messageTime: '2026-12-15T09:00:00+08:00',
    isIncomplete: false,
    domIndex: 0,
    cssPath: 'div.chat-list > div:nth-child(1)',
    testid: 'message-user',
    textHash: 'b'.repeat(40),
    ...overrides,
  };
}

describe('归一化', () => {
  it('输出契约字段，dom_locator 四个必填项齐全', () => {
    const [message] = normalizeMessages([raw()], {
      platform: 'deepseek',
      adapterVersion: 'ds-1.0.0',
      collectedAt: '2026-12-15T10:00:00+08:00',
    });

    expect(Object.keys(message).sort()).toEqual(
      [
        'client_index',
        'collected_at',
        'content',
        'content_format',
        'dom_locator',
        'is_incomplete',
        'message_time',
        'platform_message_id',
        'role',
      ].sort(),
    );
    expect(message.dom_locator.schema_version).toBe(1);
    expect(message.dom_locator.adapter_version).toBe('ds-1.0.0');
    expect(message.dom_locator.message_index).toBe(0);
    expect(message.dom_locator.text_hash).toBe('b'.repeat(40));
    expect(message.dom_locator.platform).toBe('deepseek');
  });

  it('client_index 从给定起点连续编号（增量接续本地 last_count）', () => {
    const messages = normalizeMessages(
      [raw({ domIndex: 0 }), raw({ role: 'assistant', content: '回答', domIndex: 1 })],
      { platform: 'deepseek', adapterVersion: 'ds-1.0.0', collectedAt: '2026-12-15T10:00:00+08:00', startClientIndex: 120 },
    );
    expect(messages.map((m) => m.client_index)).toEqual([120, 121]);
    // message_index 仍是页面顺序，不是会话序号
    expect(messages.map((m) => m.dom_locator.message_index)).toEqual([0, 1]);
  });

  it('缺失字段用 null，不伪造时间', () => {
    const [message] = normalizeMessages(
      [raw({ platformMessageId: null, messageTime: null, cssPath: undefined, testid: undefined })],
      { platform: 'deepseek', adapterVersion: 'ds-1.0.0', collectedAt: '2026-12-15T10:00:00+08:00' },
    );
    expect(message.platform_message_id).toBeNull();
    expect(message.message_time).toBeNull();
    expect(message.dom_locator.css_path).toBeUndefined();
    expect(message.dom_locator.testid).toBeUndefined();
  });

  it('提交门槛：至少 1 条 user + 1 条 assistant', () => {
    expect(hasBothRoles([{ role: 'user' }, { role: 'assistant' }])).toBe(true);
    expect(hasBothRoles([{ role: 'user' }, { role: 'user' }])).toBe(false);
    expect(hasBothRoles([])).toBe(false);
  });
});
