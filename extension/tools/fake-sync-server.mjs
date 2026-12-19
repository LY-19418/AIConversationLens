#!/usr/bin/env node
/**
 * 本地假同步服务（E1-04 用，不依赖后端）。
 *
 * 只实现 A-01 与 A-03 的必要分支，用来在没有 Go 后端时验证：
 * 鉴权、幂等重放、同键异体 30010、501 条 30009、单条超长 rejected、partial。
 * 按真实契约（docs/03 4.4）构造响应，不新增字段。
 *
 * 用法：node tools/fake-sync-server.mjs --port 8099 --token dev-token
 */
import { createHash, randomUUID } from 'node:crypto';
import { createServer } from 'node:http';
import { pathToFileURL } from 'node:url';

export function createFakeServer(options = {}) {
  const token = options.token ?? 'dev-token';
  /** key → { hash, status, body } */
  const idempotency = new Map();
  /** conversationKey → { id, maxSeqNo, messages: Map<dedupeKey, {seqNo, hash}> } */
  const conversations = new Map();
  let nextConversationId = 9000;
  let requestCounter = 0;
  /** conversationKey -> [{ status, code, message, retryAfterSeconds, times }] */
  const injectedFaults = new Map();

  const takeFault = (conversationKey) => {
    const queue = injectedFaults.get(conversationKey);
    if (!queue || queue.length === 0) return null;
    const fault = queue[0];
    fault.times -= 1;
    if (fault.times <= 0) queue.shift();
    if (queue.length === 0) injectedFaults.delete(conversationKey);
    return fault;
  };

  const envelope = (data, message = 'ok') => ({
    code: 0,
    message,
    data,
    request_id: `fake-${++requestCounter}-${randomUUID().slice(0, 8)}`,
  });

  const failure = (code, message, details) => ({ code, message, data: null, request_id: `fake-${++requestCounter}`, ...(details ? { details } : {}) });

  const canonical = (body) => {
    const walk = (value) => {
      if (Array.isArray(value)) return value.map(walk);
      if (value && typeof value === 'object') {
        const out = {};
        for (const key of Object.keys(value).sort()) out[key] = walk(value[key]);
        return out;
      }
      return value;
    };
    return JSON.stringify(walk(body));
  };

  const hashOf = (text) => createHash('sha256').update(text).digest('hex');

  const server = createServer((req, res) => {
    const send = (status, payload, extraHeaders = {}) => {
      const body = JSON.stringify(payload);
      res.writeHead(status, {
        'Content-Type': 'application/json; charset=utf-8',
        ...extraHeaders,
      });
      res.end(body);
    };

    const auth = req.headers.authorization ?? '';
    const isHealth = (req.url ?? '').startsWith('/api/v1/health');

    if (!auth.startsWith('Bearer ')) {
      send(401, failure(20001, '缺少访问令牌'));
      return;
    }
    if (auth.slice('Bearer '.length) !== token) {
      send(401, failure(20002, '访问令牌不正确'));
      return;
    }

    if (isHealth && req.method === 'GET') {
      send(200, envelope({ status: 'ok', version: '0.1.0' }));
      return;
    }

    if ((req.url ?? '').startsWith('/api/v1/conversations/sync') && req.method === 'POST') {
      const chunks = [];
      req.on('data', (chunk) => chunks.push(chunk));
      req.on('end', () => {
        const raw = Buffer.concat(chunks);
        if (raw.byteLength > 8 * 1024 * 1024) {
          send(413, failure(10006, '请求体过大'));
          return;
        }

        const key = req.headers['idempotency-key'];
        if (!key) {
          send(400, failure(10001, '缺少 Idempotency-Key'));
          return;
        }

        const hash = createHash('sha256').update(canonical(JSON.parse(raw.toString('utf8')))).digest('hex');
        const existing = idempotency.get(key);
        if (existing) {
          if (existing.hash !== hash) {
            send(409, failure(30010, '幂等键被用于不同内容'));
            return;
          }
          send(existing.status, { ...existing.body, data: { ...existing.body.data, idempotent_replay: true } });
          return;
        }

        const body = JSON.parse(raw.toString('utf8'));
        if (raw.byteLength > 8 * 1024 * 1024) {
          send(413, failure(10006, '请求体过大'));
          return;
        }
        if (Array.isArray(body.messages) && body.messages.length > 500) {
          send(400, failure(30009, '单批消息超过 500 条'));
          return;
        }
        if (!Array.isArray(body.messages) || body.messages.length === 0) {
          send(400, failure(30009, '没有可同步的消息'));
          return;
        }

        const conversationKey = `${body.conversation.platform}:${body.conversation.platform_conversation_id}`;

        const fault = takeFault(conversationKey);
        if (fault) {
          const headers = {};
          if (fault.retryAfterSeconds != null) {
            headers['Retry-After'] = String(fault.retryAfterSeconds);
          }
          send(fault.status ?? 429, failure(fault.code, fault.message ?? 'injected fault'), headers);
          return;
        }

        let conversation = conversations.get(conversationKey);
        let conversationCreated = false;
        if (!conversation) {
          conversation = { id: ++nextConversationId, maxSeqNo: -1, messages: new Map() };
          conversations.set(conversationKey, conversation);
          conversationCreated = true;
        }

        const results = [];
        let inserted = 0;
        let updated = 0;
        let unchanged = 0;
        let rejected = 0;

        for (const message of body.messages) {
          const content = String(message.content ?? '');
          if (Buffer.byteLength(content, 'utf8') > 65536) {
            rejected += 1;
            results.push({
              client_index: message.client_index,
              status: 'rejected',
              error_code: 10004,
              error_message: '消息内容过长',
            });
            continue;
          }

          const dedupeKey = message.platform_message_id
            ? `pm:${message.platform_message_id}`
            : `h:${hashOf(content)}:${message.client_index}`;
          const digest = hashOf(content);
          const found = conversation.messages.get(dedupeKey);

          if (!found) {
            const seqNo = ++conversation.maxSeqNo;
            conversation.messages.set(dedupeKey, { seqNo, hash: digest });
            inserted += 1;
            results.push({ client_index: message.client_index, status: 'inserted', message_id: 900000 + seqNo, seq_no: seqNo });
            continue;
          }

          if (found.hash === digest) {
            unchanged += 1;
            continue;
          }

          found.hash = digest;
          updated += 1;
          results.push({ client_index: message.client_index, status: 'updated', message_id: 900000 + found.seqNo, seq_no: found.seqNo });
        }

        const syncState = rejected === 0 ? 'synced' : inserted + updated + unchanged === 0 ? 'failed' : 'partial';
        const payload = envelope({
          conversation_id: conversation.id,
          conversation_created: conversationCreated,
          idempotent_replay: false,
          batch: { received: body.messages.length, inserted, updated, unchanged, rejected },
          results,
          cursor: { max_seq_no: conversation.maxSeqNo, last_message_at: null },
          split_job: inserted > 0 ? { id: 7000, status: 'queued' } : null,
          conversation: {
            id: conversation.id,
            title: body.conversation.title ?? '',
            message_count: conversation.messages.size,
            sync_state: syncState,
          },
        });

        idempotency.set(key, { hash, status: 200, body: payload });
        send(200, payload);
      });
      return;
    }

    send(404, failure(10001, '接口不存在'));
  });

  return {
    server,
    /** 测试用：给某个会话注入一次真实错误码（默认 429/30015，带 Retry-After: 2） */
    injectFault(platformConversationId, fault = {}) {
      const key = `deepseek:${platformConversationId}`;
      const list = injectedFaults.get(key) ?? [];
      list.push({
        status: 429,
        code: 30015,
        message: '上一次同步还在处理中',
        retryAfterSeconds: 2,
        times: 1,
        ...fault,
      });
      injectedFaults.set(key, list);
    },
    async listen(port = 0) {
      await new Promise((resolve, reject) => {
        server.once('error', reject);
        server.listen(port, '127.0.0.1', resolve);
      });
      const address = server.address();
      return typeof address === 'object' && address ? address.port : port;
    },
    async close() {
      await new Promise((resolve) => server.close(resolve));
    },
  };
}

const isMain = process.argv[1] && import.meta.url === pathToFileURL(process.argv[1]).href;
if (isMain) {
  const args = process.argv.slice(2);
  const getArg = (name, fallback) => {
    const index = args.indexOf(`--${name}`);
    return index >= 0 ? args[index + 1] : fallback;
  };
  const port = Number(getArg('port', '8099'));
  const token = getArg('token', 'dev-token');
  const fake = createFakeServer({ token });
  const actualPort = await fake.listen(port);
  console.log(`[fake-sync] http://127.0.0.1:${actualPort} token=${token}`);
}
