import { ERROR_MESSAGES } from '../api/client';
import type { JobStatus } from '../api/types';

export const JOB_STATUS_ORDER: JobStatus[] = [
  'queued',
  'running',
  'succeeded',
  'partial',
  'failed',
  'skipped',
  'canceled',
];

export const JOB_STATUS_META: Record<JobStatus, { label: string; tone: string }> = {
  queued: { label: '排队中', tone: 'processing' },
  running: { label: '处理中', tone: 'processing' },
  succeeded: { label: '已完成', tone: 'success' },
  partial: { label: '部分成功', tone: 'warning' },
  failed: { label: '失败', tone: 'danger' },
  skipped: { label: '已跳过', tone: 'neutral' },
  canceled: { label: '已取消', tone: 'neutral' },
};

export const JOB_TYPE_LABELS: Record<string, string> = {
  split: '拆分',
  resplit: '重新拆分',
};

export function isJobStatus(value: string): value is JobStatus {
  return (JOB_STATUS_ORDER as string[]).includes(value);
}

export function jobStatusMeta(status: string): { label: string; tone: string } {
  return JOB_STATUS_META[status as JobStatus] ?? { label: status, tone: 'neutral' };
}

export function jobTypeLabel(type: string): string {
  return JOB_TYPE_LABELS[type] ?? type;
}

/** 把任务里的 error_code 字符串映射成 4.6 的中文说明；未知码返回 null。 */
export function jobErrorHint(code: string | null): string | null {
  if (!code) return null;
  const numeric = Number(code);
  if (!Number.isFinite(numeric)) return null;
  return ERROR_MESSAGES[numeric] ?? null;
}

export function formatDuration(ms: number | null): string {
  if (ms === null || ms === undefined) return '—';
  if (ms < 1000) return `${ms} 毫秒`;
  const seconds = ms / 1000;
  return `${Number.isInteger(seconds) ? seconds : seconds.toFixed(1)} 秒`;
}
