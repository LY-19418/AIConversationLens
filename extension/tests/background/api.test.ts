import { beforeEach, describe, expect, it, vi } from 'vitest';
import { checkHealth, postSyncBatch, resetFetchImpl, setFetchImpl } from '../../src/background/api';
import { writeConsent } from '../../src/shared/storage';
import { clearToken, resetTokenCache, writeToken } from '../../src/shared/tokenStore';
import { CONSENT_VERSION } from '../../src/shared/storage';

const PAYLOAD = JSON.stringify({ client_version: '0.1.0', messages: [] });

function okEnvelope(): string {
  return JSON.stringify({
    code: 0,
    message: 'ok',
    data: {
      conversation_id: 1,
      conversation_created: true,
      idempotent_replay: false,
      batch: { received: 3, inserted: 3, updated: 0, unchanged: 0, rejected: 0 },
      results: [],
      cursor: { max_seq_no: 2, last_message_at: null },
      split_job: { id: 9, status: 'queued' },
      conversation: { id: 1, title: 't', message_count: 3, sync_state: 'synced' },
    },
    request_id: 'req-1',
  });
}

async function grantConsent(): Promise<void> {
  await writeConsent({ granted: true, version: CONSENT_VERSION, grantedAt: new Date().toISOString() });
}

describe('出网边界：未授权零网络', () => {
  let fetchSpy: ReturnType<typeof vi.fn>;

  beforeEach(async () => {
    await writeConsent({ granted: false, version: CONSENT_VERSION, grantedAt: null });
    await clearToken();
    resetTokenCache();
    fetchSpy = vi.fn(async () => new Response(okEnvelope(), { status: 200 }));
    setFetchImpl(fetchSpy as unknown as typeof fetch);
  });

  it('未同意隐私告知时不同步，也不发请求', async () => {
    const result = await postSyncBatch(PAYLOAD, 'key-1');
    expect(result.ok).toBe(false);
    expect(result.errorCode).toBe('CONSENT_REQUIRED');
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('未同意时健康检查也不发请求', async () => {
    const result = await checkHealth();
    expect(result.ok).toBe(false);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('已同意但缺 Token 时返回 20001，不发请求', async () => {
    await grantConsent();
    const result = await postSyncBatch(PAYLOAD, 'key-2');
    expect(result.errorCode).toBe(20001);
    expect(fetchSpy).not.toHaveBeenCalled();
  });

  it('配置齐全后只发一次请求，带 Bearer 与 Idempotency-Key', async () => {
    await grantConsent();
    await writeToken('dev-token');
    resetTokenCache();

    const result = await postSyncBatch(PAYLOAD, 'key-3');
    expect(result.ok).toBe(true);
    expect(result.data?.batch.inserted).toBe(3);
    expect(fetchSpy).toHaveBeenCalledTimes(1);

    const [url, init] = fetchSpy.mock.calls[0] as [string, RequestInit];
    expect(url).toBe('http://127.0.0.1:8080/api/v1/conversations/sync');
    expect(init.method).toBe('POST');
    expect(init.body).toBe(PAYLOAD);
    const headers = init.headers as Record<string, string>;
    expect(headers.Authorization).toBe('Bearer dev-token');
    expect(headers['Idempotency-Key']).toBe('key-3');
  });

  it('401 映射为 20002，不抛异常', async () => {
    await grantConsent();
    await writeToken('bad-token');
    resetTokenCache();
    setFetchImpl(
      vi.fn(async () =>
        new Response(JSON.stringify({ code: 20002, message: '访问令牌不正确', data: null }), {
          status: 401,
        }),
      ) as unknown as typeof fetch,
    );

    const result = await postSyncBatch(PAYLOAD, 'key-4');
    expect(result.ok).toBe(false);
    expect(result.errorCode).toBe(20002);
    expect(result.message).toBe('访问令牌不正确');
  });

  it('网络异常标记 NETWORK，可被退避重试', async () => {
    await grantConsent();
    await writeToken('dev-token');
    resetTokenCache();
    setFetchImpl(
      vi.fn(async () => {
        throw new TypeError('fetch failed');
      }) as unknown as typeof fetch,
    );

    const result = await postSyncBatch(PAYLOAD, 'key-5');
    expect(result.errorCode).toBe('NETWORK');
  });

  it('健康检查先打 /health，再打受保护接口验令牌', async () => {
    await grantConsent();
    await writeToken('dev-token');
    resetTokenCache();
    const result = await checkHealth();
    expect(result.ok).toBe(true);
    const urls = fetchSpy.mock.calls.map((call) => (call as [string])[0]);
    expect(urls[0]).toBe('http://127.0.0.1:8080/health');
    expect(urls[1]).toBe('http://127.0.0.1:8080/api/v1/overview');
    expect((fetchSpy.mock.calls[1] as [string, RequestInit])[1].headers).toEqual({
      Authorization: 'Bearer dev-token',
    });
    resetFetchImpl();
  });

  it('/health 正常但令牌错误时，健康检查返回令牌不正确', async () => {
    await grantConsent();
    await writeToken('bad-token');
    resetTokenCache();
    setFetchImpl(
      vi.fn(async (url: string) => {
        if (url.endsWith('/health')) {
          return new Response(JSON.stringify({ code: 0, message: 'ok', data: {}, request_id: 'r-1' }), {
            status: 200,
          });
        }
        return new Response(JSON.stringify({ code: 20002, message: '访问令牌不正确', data: null }), {
          status: 401,
        });
      }) as unknown as typeof fetch,
    );

    const result = await checkHealth();
    expect(result.ok).toBe(false);
    expect(result.message).toContain('访问令牌');
    resetFetchImpl();
  });
});
