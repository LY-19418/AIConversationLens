/**
 * 采集结果落地：本地去重 → 切批 → 入队 → 立即尝试发送 → 汇总结果。
 * 所有出网都发生在 queue.ts → api.ts；本文件不 fetch。
 */
import { planBatches } from '../shared/batch';
import { dedupeMessages, filterAlreadySynced, rememberKeys, type DedupeAccessor } from '../shared/dedupe';
import type { SubmitMessagesPayload } from '../shared/messages';
import {
  isConsentGranted,
  readCursor,
  readQueuePause,
  readSettings,
  readStats,
  writeCursor,
  writeStats,
} from '../shared/storage';
import type { CollectOutcome, SyncMessage } from '../shared/types';
import { conversationKeyOf, enqueueBatch, flushQueue } from './queue';

function emptyOutcome(status: CollectOutcome['status'], message: string, received = 0): CollectOutcome {
  return {
    status,
    received,
    inserted: 0,
    updated: 0,
    unchanged: 0,
    rejected: 0,
    message,
  };
}

function hasBothRoles(messages: readonly { role: string }[]): boolean {
  let hasUser = false;
  let hasAssistant = false;
  for (const message of messages) {
    if (message.role === 'user') hasUser = true;
    if (message.role === 'assistant') hasAssistant = true;
    if (hasUser && hasAssistant) return true;
  }
  return false;
}

/** 重新分配 client_index：去重后按 DOM 顺序连续编号，增量时接续本地计数。 */
function reindex(messages: SyncMessage[], startIndex: number): SyncMessage[] {
  return messages.map((message, index) => ({ ...message, client_index: startIndex + index }));
}

/** SyncMessage 用 snake_case，取字段走 accessor，避免改动契约对象结构。 */
const SYNC_ACCESSOR: DedupeAccessor<SyncMessage> = {
  role: (message) => message.role,
  content: (message) => message.content,
  platformMessageId: (message) => message.platform_message_id,
};

export async function submitCollected(payload: SubmitMessagesPayload): Promise<CollectOutcome> {
  const received = payload.messages.length;

  if (!(await isConsentGranted())) {
    return emptyOutcome('unauthorized', '需要先同意采集规则才能同步。', received);
  }

  const settings = await readSettings();
  if (settings.paused) {
    return emptyOutcome('paused', '采集已暂停，恢复后才能同步。', received);
  }
  if (!settings.collectEnabled.deepseek) {
    return emptyOutcome('disabled', '还没有开启 DeepSeek 采集。', received);
  }

  const queuePause = await readQueuePause();
  if (queuePause.paused) {
    return emptyOutcome('error', queuePause.reason ?? '同步已暂停。', received);
  }

  if (!hasBothRoles(payload.messages)) {
    return emptyOutcome('insufficient', '这个会话还没有形成一问一答，先聊两句再采集。', received);
  }

  const conversation = payload.conversation;
  const conversationKey = conversationKeyOf(
    conversation.platform,
    conversation.platform_conversation_id,
  );
  const cursor = await readCursor(conversation.platform, conversation.platform_conversation_id);

  const { kept, dropped } = dedupeMessages(payload.messages, SYNC_ACCESSOR);
  const { fresh, skipped } = filterAlreadySynced(kept, cursor.seenKeys, SYNC_ACCESSOR);

  if (fresh.length === 0) {
    // 没有新消息，但队列里可能有上次失败（如令牌错误）的批次，先补传一次
    const flush = await flushQueue();
    if (flush.paused) {
      return emptyOutcome('error', flush.pausedReason ?? '同步已暂停。', received);
    }
    if (flush.inserted > 0 || flush.updated > 0) {
      const outcome: CollectOutcome = {
        status: 'synced',
        received,
        inserted: flush.inserted,
        updated: flush.updated,
        unchanged: flush.unchanged + skipped + dropped.length,
        rejected: flush.rejected,
        message: `已补传：新增 ${flush.inserted} 条，更新 ${flush.updated} 条。`,
      };
      await recordOutcome(outcome, conversation.title);
      return outcome;
    }

    const outcome: CollectOutcome = {
      status: 'synced',
      received,
      inserted: 0,
      updated: 0,
      unchanged: skipped + dropped.length,
      rejected: 0,
      message: `已存在 ${skipped + dropped.length} 条，没有新增内容。`,
    };
    await recordOutcome(outcome, conversation.title);
    return outcome;
  }

  const baseSeqNo = cursor.maxSeqNo;
  const startIndex = cursor.lastCount;
  const reindexed = reindex(fresh, startIndex);

  const plan = planBatches(conversation, reindexed, {
    clientVersion: payload.clientVersion || settings.clientVersion,
    adapterVersion: payload.adapterVersion,
    collectedAt: payload.collectedAt,
    baseSeqNo,
    createSplitJob: true,
  });

  const enqueued: SyncMessage[] = [];
  let queueFull = false;

  for (const batch of plan.batches) {
    try {
      await enqueueBatch({
        conversationKey,
        payloadJson: batch.payloadJson,
        messageCount: batch.messageCount,
        bytes: batch.bytes,
      });
      enqueued.push(...batch.messages);
    } catch (error) {
      if (error instanceof Error && error.message === 'QUEUE_FULL') {
        queueFull = true;
        break;
      }
      throw error;
    }
  }

  const accepted = enqueued.length;

  // 先记乐观游标再发送：30011 时队列能按批次回滚这个计数；
  // 发送成功只补 maxSeqNo，不会丢失本次已入队的条数。
  if (accepted > 0) {
    await writeCursor(conversation.platform, conversation.platform_conversation_id, {
      ...cursor,
      lastCount: startIndex + accepted,
      lastCollectedAt: new Date().toISOString(),
      seenKeys: rememberKeys(cursor.seenKeys, enqueued, 4000, SYNC_ACCESSOR),
    });
  }

  const flush = await flushQueue();

  const rejected = flush.rejected + plan.tooLong.length;

  let status: CollectOutcome['status'] = 'synced';
  let message = '';

  if (flush.paused) {
    status = 'error';
    message = flush.pausedReason ?? '同步已暂停，稍后恢复后会自动重试。';
  } else if (accepted === 0 && plan.tooLong.length > 0) {
    status = 'failed';
    message = `有 ${plan.tooLong.length} 条消息过长，未同步。`;
  } else if (flush.attempted > 0 && flush.done === 0) {
    status = 'failed';
    message = flush.lastMessage || '同步失败，稍后会自动重试。';
  } else if (rejected > 0) {
    status = 'partial';
    message = `部分消息未同步（${rejected} 条），其余已保存。`;
  } else if (flush.pending > 0) {
    status = 'partial';
    message = `已入队 ${accepted} 条，网络恢复后会自动补传。`;
  } else {
    status = 'synced';
    message = `已同步：新增 ${flush.inserted} 条，已存在 ${flush.unchanged + skipped + dropped.length} 条。`;
  }

  if (queueFull) {
    status = status === 'synced' ? 'partial' : status;
    message = '待同步数据过多，已暂停继续入队，稍后自动补传。';
  }

  const outcome: CollectOutcome = {
    status,
    received,
    inserted: flush.inserted,
    updated: flush.updated,
    unchanged: flush.unchanged + skipped + dropped.length,
    rejected,
    message,
    ...(flush.lastErrorCode != null ? { errorCode: flush.lastErrorCode } : {}),
  };

  await recordOutcome(outcome, conversation.title);
  return outcome;
}

async function recordOutcome(outcome: CollectOutcome, conversationTitle: string): Promise<void> {
  const previous = await readStats();
  await writeStats({
    lastRunAt: new Date().toISOString(),
    lastOutcome: outcome,
    lastConversationTitle: conversationTitle || previous.lastConversationTitle,
  });
}
