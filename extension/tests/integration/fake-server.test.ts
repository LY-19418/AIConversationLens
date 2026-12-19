import { afterAll, beforeAll, describe, expect, it } from 'vitest';
import { postSyncBatch } from '../../src/background/api';
import { CONSENT_VERSION, writeConsent, writeSettings } from '../../src/shared/storage';
import { resetTokenCache, writeToken } from '../../src/shared/tokenStore';
import { planBatches } from '../../src/shared/batch';
import type { SyncMessage } from '../../src/shared/types';

/**
 * 用本地假服务验证扩展的协议行为，不依赖 Go 后端。
 * 覆盖：鉴权、幂等重放、同键异体、501 条上限、单条超长 partial。
 */
type FakeServerModule = {
  createFakeServer: (options?: { token?: string }) => {
    listen: (port?: number) => Promise<number>;
    close: () => Promise<void>;
    /** 测试用：给某会话注入一次真实错误码 */
    injectFault: (
      platformConversationId: string,
      fault?: {
        status?: number;
        code?: number;
        message?: string;
        retryAfterSeconds?: number;
        times?: number;
      },
    ) => void;
  };
};

const TOKEN = 'fake-token';
let fake: Awaited<ReturnType<FakeServerModule['createFakeServer']>> | null = null;
let baseUrl = '';

function message(index: number, content: string): SyncMessage {
  return {
    client_index: index,
    role: index % 2 === 0 ? 'user' : 'assistant',
    content,
    content_format: 'markdown',
    platform_message_id: `fake-m-${index}`,
    message_time: null,
    collected_at: '2026-12-15T09:30:00+08:00',
    is_incomplete: false,
    dom_locator: {
      schema_version: 1,
      platform: 'deepseek',
      adapter_version: 'ds-1.0.0',
      message_index: index,
      platform_message_id: `fake-m-${index}`,
      text_hash: 'f'.repeat(40),
      collected_at: '2026-12-15T09:30:00+08:00',
    },
  };
}

function payloadJson(conversationId: string, messages: SyncMessage[]): string {
  return JSON.stringify({
    client_version: '0.1.0',
    adapter_version: 'ds-1.0.0',
    collected_at: '2026-12-15T09:30:00+08:00',
    conversation: {
      platform: 'deepseek',
      platform_conversation_id: conversationId,
      title: '假服务联调（构造数据）',
      url: `https://chat.deepseek.com/a/chat/s/${conversationId}`,
      is_deleted_on_platform: false,
    },
    messages,
    options: { create_split_job: true, base_seq_no: -1 },
  });
}

beforeAll(async () => {
  const path = '../../tools/fake-sync-server.mjs';
  const module = (await import(/* @vite-ignore */ path)) as FakeServerModule;
  fake = module.createFakeServer({ token: TOKEN });
  const port = await fake.listen(0);
  baseUrl = `http://127.0.0.1:${port}`;

  await writeSettings({ serverUrl: baseUrl });
  await writeConsent({ granted: true, version: CONSENT_VERSION, grantedAt: new Date().toISOString() });
  await writeToken(TOKEN);
  resetTokenCache();
});

afterAll(async () => {
  await fake?.close();
});

describe('假服务联调（扩展协议）', () => {
  it('错误令牌返回 20002', async () => {
    const result = await postSyncBatch(payloadJson('fake-auth', [message(0, 'a'), message(1, 'b')]), crypto.randomUUID(), {
      serverUrl: baseUrl,
      token: 'wrong-token',
    });
    expect(result.ok).toBe(false);
    expect(result.errorCode).toBe(20002);
  });

  it('新增 → 同键重放 → 换 key 不重复', async () => {
    const payload = payloadJson('fake-main', [message(0, '问题一'), message(1, '回答一')]);
    const key = crypto.randomUUID();

    const first = await postSyncBatch(payload, key);
    expect(first.ok).toBe(true);
    expect(first.data?.batch.inserted).toBe(2);
    expect(first.data?.cursor.max_seq_no).toBe(1);

    const replay = await postSyncBatch(payload, key);
    expect(replay.data?.idempotent_replay).toBe(true);

    const again = await postSyncBatch(payload, crypto.randomUUID());
    expect(again.data?.batch.inserted).toBe(0);
    expect(again.data?.batch.unchanged).toBe(2);
  });

  it('同键异体返回 30010', async () => {
    const payload = payloadJson('fake-conflict', [message(0, 'x'), message(1, 'y')]);
    const key = crypto.randomUUID();
    await postSyncBatch(payload, key);

    const parsed = JSON.parse(payload);
    const tampered = JSON.stringify({ ...parsed, conversation: { ...parsed.conversation, title: '改过' } });
    const result = await postSyncBatch(tampered, key);
    expect(result.errorCode).toBe(30010);
  });

  it('501 条被拒（30009），扩展侧本应先切批', async () => {
    const messages = Array.from({ length: 501 }, (_, index) => message(index, `消息 ${index}`));
    const result = await postSyncBatch(payloadJson('fake-overflow', messages), crypto.randomUUID());
    expect(result.errorCode).toBe(30009);
  });

  it('单条超 64KB 只拒该条，其余落库（partial）', async () => {
    const oversized = 'z'.repeat(70 * 1024);
    const result = await postSyncBatch(
      payloadJson('fake-partial', [message(0, '正常提问'), message(1, oversized), message(2, '再问一句')]),
      crypto.randomUUID(),
    );

    expect(result.ok).toBe(true);
    expect(result.data?.batch.rejected).toBe(1);
    expect(result.data?.batch.inserted).toBe(2);
    expect(result.data?.conversation.sync_state).toBe('partial');
    expect(result.data?.results.filter((item) => item.status === 'rejected')).toHaveLength(1);
  });

  it('30011 顺序冲突：可重试，同 key 重传后成功', async () => {
    const conversationId = 'fake-seq-conflict';
    fake?.injectFault(conversationId, {
      status: 409,
      code: 30011,
      message: '消息顺序冲突，请重试',
      retryAfterSeconds: undefined,
    });

    const payload = payloadJson(conversationId, [message(0, '冲突前的提问'), message(1, '冲突前的回答')]);
    const key = crypto.randomUUID();

    const first = await postSyncBatch(payload, key);
    expect(first.ok).toBe(false);
    expect(first.status).toBe(409);
    expect(first.errorCode).toBe(30011);

    const retry = await postSyncBatch(payload, key);
    expect(retry.ok).toBe(true);
    expect(retry.data?.batch.inserted).toBe(2);
    expect(retry.data?.idempotent_replay).toBe(false);
  });

  it('30015 同键处理中：返回 Retry-After，扩展按它退避', async () => {
    const conversationId = 'fake-in-progress';
    fake?.injectFault(conversationId, {
      status: 429,
      code: 30015,
      message: '上一次同步还在处理中',
      retryAfterSeconds: 3,
    });

    const result = await postSyncBatch(
      payloadJson(conversationId, [message(0, '处理中的提问'), message(1, '处理中的回答')]),
      crypto.randomUUID(),
    );

    expect(result.ok).toBe(false);
    expect(result.status).toBe(429);
    expect(result.errorCode).toBe(30015);
    expect(result.retryAfterMs).toBe(3000);
  });

  it('扩展切批后每批都能通过 500 条限制', async () => {
    const messages = Array.from({ length: 600 }, (_, index) => message(index, `批量消息 ${index}`));
    const plan = planBatches(
      {
        platform: 'deepseek',
        platform_conversation_id: 'fake-batches',
        title: '切批',
        url: 'https://chat.deepseek.com/a/chat/s/fake-batches',
        is_deleted_on_platform: false,
      },
      messages,
      {
        clientVersion: '0.1.0',
        adapterVersion: 'ds-1.0.0',
        collectedAt: '2026-12-15T09:30:00+08:00',
        baseSeqNo: -1,
      },
    );

    expect(plan.batches).toHaveLength(2);
    for (const batch of plan.batches) {
      const result = await postSyncBatch(batch.payloadJson, crypto.randomUUID());
      expect(result.ok).toBe(true);
    }
  });
});
