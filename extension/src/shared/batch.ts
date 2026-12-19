/**
 * 批次切分与请求体生成（docs/03 4.4.5、docs/09 §6）。
 * 两个上限必须同时守：≤500 条 且 请求体 ≤8MB（按 UTF-8 字节，预留 64KB 给 JSON 结构）。
 * 生成的 payloadJson 是**原始请求体字符串**，入队后重试必须字节级一致（docs/09 §7）。
 */
import {
  MAX_CONTENT_BYTES,
  MAX_MESSAGES_PER_BATCH,
  MAX_REQUEST_BYTES,
  REQUEST_BYTES_RESERVE,
} from './constants';
import { utf8ByteLength } from './hash';
import type { SyncConversation, SyncMessage, SyncRequest } from './types';

export interface PayloadMeta {
  clientVersion: string;
  adapterVersion: string;
  collectedAt: string;
  baseSeqNo: number;
  createSplitJob?: boolean;
}

export interface PlannedBatch {
  payloadJson: string;
  bytes: number;
  messageCount: number;
  firstClientIndex: number;
  lastClientIndex: number;
  messages: SyncMessage[];
}

export interface BatchPlan {
  batches: PlannedBatch[];
  /** 单条正文 > 64KB，本地就不发（服务端也会拒），交给调用方提示用户 */
  tooLong: SyncMessage[];
}

export function buildSyncRequest(
  conversation: SyncConversation,
  messages: SyncMessage[],
  meta: PayloadMeta,
): SyncRequest {
  return {
    client_version: meta.clientVersion,
    adapter_version: meta.adapterVersion,
    collected_at: meta.collectedAt,
    conversation,
    messages,
    options: {
      create_split_job: meta.createSplitJob ?? true,
      base_seq_no: meta.baseSeqNo,
    },
  };
}

/** 固定顺序序列化。同一对象只序列化一次并落库，重试沿用原串。 */
export function serializeSyncRequest(request: SyncRequest): string {
  return JSON.stringify(request);
}

export function planBatches(
  conversation: SyncConversation,
  messages: SyncMessage[],
  meta: PayloadMeta,
  limits: { maxMessages?: number; maxBytes?: number } = {},
): BatchPlan {
  const maxMessages = limits.maxMessages ?? MAX_MESSAGES_PER_BATCH;
  const maxBytes = limits.maxBytes ?? MAX_REQUEST_BYTES - REQUEST_BYTES_RESERVE;

  const sendable: SyncMessage[] = [];
  const tooLong: SyncMessage[] = [];
  for (const message of messages) {
    if (utf8ByteLength(message.content) > MAX_CONTENT_BYTES) tooLong.push(message);
    else sendable.push(message);
  }

  sendable.sort((a, b) => a.client_index - b.client_index);

  const batches: PlannedBatch[] = [];
  let current: SyncMessage[] = [];

  const flush = (): void => {
    if (current.length === 0) return;
    const payloadJson = serializeSyncRequest(buildSyncRequest(conversation, current, meta));
    batches.push({
      payloadJson,
      bytes: utf8ByteLength(payloadJson),
      messageCount: current.length,
      firstClientIndex: current[0].client_index,
      lastClientIndex: current[current.length - 1].client_index,
      messages: current,
    });
    current = [];
  };

  for (const message of sendable) {
    const candidate = [...current, message];
    const candidateBytes = utf8ByteLength(
      serializeSyncRequest(buildSyncRequest(conversation, candidate, meta)),
    );

    if (candidate.length > maxMessages || candidateBytes > maxBytes) {
      if (current.length === 0) {
        // 单条就超过 8MB：不可能通过校验，单独成批并让服务端拒绝（10006）
        current = [message];
        flush();
        continue;
      }
      flush();
      current = [message];
      continue;
    }

    current = candidate;
  }

  flush();
  return { batches, tooLong };
}
