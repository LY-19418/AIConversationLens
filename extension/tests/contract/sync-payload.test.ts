import { readFileSync } from 'node:fs';
import { describe, expect, it } from 'vitest';
import { buildSyncRequest, serializeSyncRequest } from '../../src/shared/batch';
import type { SyncMessage } from '../../src/shared/types';

const contractPath = new URL('../../../contracts/a03-sync.request.inserted.json', import.meta.url);
const contract = JSON.parse(readFileSync(contractPath, 'utf8')) as {
  conversation: Record<string, unknown>;
  messages: Array<Record<string, unknown> & { dom_locator: Record<string, unknown> }>;
  options: Record<string, unknown>;
};

const message: SyncMessage = {
  client_index: 0,
  role: 'user',
  content: 'Gin 中间件里 Next 和 Abort 有什么区别？',
  content_format: 'markdown',
  platform_message_id: 'sample-msg-1',
  message_time: '2026-11-20T09:00:00+08:00',
  collected_at: '2026-12-15T09:29:50+08:00',
  is_incomplete: false,
  dom_locator: {
    schema_version: 1,
    platform: 'deepseek',
    adapter_version: 'ds-1.0.0',
    message_index: 0,
    platform_message_id: 'sample-msg-1',
    css_path: 'div.chat-list > div:nth-child(1)',
    testid: 'message-user',
    text_hash: 'c'.repeat(40),
    scroll_container: 'div[data-testid=chat-scroll]',
    collected_at: '2026-12-15T09:29:50+08:00',
  },
};

const request = buildSyncRequest(
  {
    platform: 'deepseek',
    platform_conversation_id: 'sample-conv-0001',
    title: '构造样例',
    url: 'https://chat.deepseek.com/a/chat/s/sample-conv-0001',
    is_deleted_on_platform: false,
  },
  [message],
  {
    clientVersion: '0.1.0',
    adapterVersion: 'ds-1.0.0',
    collectedAt: '2026-12-15T09:30:00+08:00',
    baseSeqNo: -1,
  },
);

const generated = JSON.parse(serializeSyncRequest(request)) as typeof contract;

describe('契约一致性（A-03 请求体）', () => {
  it('顶层字段与 contracts 样例完全一致，没有多余字段', () => {
    expect(Object.keys(generated).sort()).toEqual(
      ['client_version', 'adapter_version', 'collected_at', 'conversation', 'messages', 'options'].sort(),
    );
  });

  it('conversation 字段一致', () => {
    expect(Object.keys(generated.conversation).sort()).toEqual(
      Object.keys(contract.conversation).sort(),
    );
  });

  it('messages[] 字段一致', () => {
    expect(Object.keys(generated.messages[0]).sort()).toEqual(
      Object.keys(contract.messages[0]).sort(),
    );
  });

  it('dom_locator 字段是契约的子集，且四个必填项都在', () => {
    const contractKeys = new Set(Object.keys(contract.messages[0].dom_locator));
    for (const key of Object.keys(generated.messages[0].dom_locator)) {
      expect(contractKeys.has(key)).toBe(true);
    }
    expect(generated.messages[0].dom_locator).toHaveProperty('schema_version');
    expect(generated.messages[0].dom_locator).toHaveProperty('adapter_version');
    expect(generated.messages[0].dom_locator).toHaveProperty('message_index');
    expect(generated.messages[0].dom_locator).toHaveProperty('text_hash');
  });

  it('options 字段一致且默认建拆分任务', () => {
    expect(Object.keys(generated.options).sort()).toEqual(Object.keys(contract.options).sort());
    expect(generated.options.create_split_job).toBe(true);
  });
});
