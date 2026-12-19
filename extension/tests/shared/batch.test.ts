import { describe, expect, it } from 'vitest';
import { planBatches, serializeSyncRequest, buildSyncRequest } from '../../src/shared/batch';
import { MAX_CONTENT_BYTES, MAX_MESSAGES_PER_BATCH } from '../../src/shared/constants';
import type { SyncConversation, SyncMessage } from '../../src/shared/types';

const conversation: SyncConversation = {
  platform: 'deepseek',
  platform_conversation_id: 'conv-1',
  title: '测试会话',
  url: 'https://chat.deepseek.com/a/chat/s/conv-1',
  is_deleted_on_platform: false,
};

function makeMessage(index: number, content: string): SyncMessage {
  return {
    client_index: index,
    role: index % 2 === 0 ? 'user' : 'assistant',
    content,
    content_format: 'markdown',
    platform_message_id: `m-${index}`,
    message_time: null,
    collected_at: '2026-12-15T09:00:00+08:00',
    is_incomplete: false,
    dom_locator: {
      schema_version: 1,
      platform: 'deepseek',
      adapter_version: 'ds-1.0.0',
      message_index: index,
      platform_message_id: `m-${index}`,
      text_hash: 'a'.repeat(40),
      collected_at: '2026-12-15T09:00:00+08:00',
    },
  };
}

const meta = {
  clientVersion: '0.1.0',
  adapterVersion: 'ds-1.0.0',
  collectedAt: '2026-12-15T09:00:00+08:00',
  baseSeqNo: -1,
};

describe('批次切分', () => {
  it('600 条按 500 条上限切成 2 批', () => {
    const messages = Array.from({ length: 600 }, (_, index) => makeMessage(index, `消息 ${index}`));
    const plan = planBatches(conversation, messages, meta);

    expect(plan.batches).toHaveLength(2);
    expect(plan.batches[0].messageCount).toBe(MAX_MESSAGES_PER_BATCH);
    expect(plan.batches[1].messageCount).toBe(100);
    expect(plan.tooLong).toHaveLength(0);
    expect(plan.batches[0].firstClientIndex).toBe(0);
    expect(plan.batches[1].lastClientIndex).toBe(599);
  });

  it('按 UTF-8 字节再切：8MB 提前于 500 条触发', () => {
    const big = 'x'.repeat(50 * 1024);
    const messages = Array.from({ length: 200 }, (_, index) => makeMessage(index, `${index}-${big}`));
    const plan = planBatches(conversation, messages, meta);

    expect(plan.batches.length).toBeGreaterThan(1);
    for (const batch of plan.batches) {
      expect(batch.messageCount).toBeLessThanOrEqual(MAX_MESSAGES_PER_BATCH);
      expect(batch.bytes).toBeLessThanOrEqual(8 * 1024 * 1024);
    }
    const total = plan.batches.reduce((sum, batch) => sum + batch.messageCount, 0);
    expect(total).toBe(200);
  });

  it('单条超过 64KB 不进批次，单独列出', () => {
    const oversize = 'y'.repeat(MAX_CONTENT_BYTES + 1);
    const messages = [makeMessage(0, '正常'), makeMessage(1, oversize)];
    const plan = planBatches(conversation, messages, meta);

    expect(plan.tooLong).toHaveLength(1);
    expect(plan.tooLong[0].client_index).toBe(1);
    expect(plan.batches[0].messageCount).toBe(1);
  });

  it('payload 字段与契约一致，client_index 升序', () => {
    const messages = [makeMessage(5, 'b'), makeMessage(2, 'a')];
    const plan = planBatches(conversation, messages, meta);
    const parsed = JSON.parse(plan.batches[0].payloadJson);

    expect(Object.keys(parsed).sort()).toEqual(
      ['adapter_version', 'client_version', 'collected_at', 'conversation', 'messages', 'options'].sort(),
    );
    expect(parsed.messages.map((m: { client_index: number }) => m.client_index)).toEqual([2, 5]);
    expect(parsed.options).toEqual({ create_split_job: true, base_seq_no: -1 });
    expect(parsed.adapter_version).toBe('ds-1.0.0');
  });

  it('同一请求只序列化一次：build + serialize 与切批结果一致', () => {
    const messages = [makeMessage(0, 'a')];
    const manual = serializeSyncRequest(buildSyncRequest(conversation, messages, meta));
    expect(planBatches(conversation, messages, meta).batches[0].payloadJson).toBe(manual);
  });
});
