import type { DisplayStatus, SyncState } from '../api/types';

const PLATFORM_LABELS: Record<string, string> = {
  deepseek: 'DeepSeek',
  doubao: '豆包',
  kimi: 'Kimi',
};

export function platformLabel(code: string): string {
  // 未识别值显示原始字符串，不猜平台（C-47）。
  return PLATFORM_LABELS[code] ?? code;
}

export const DISPLAY_STATUS_META: Record<DisplayStatus, { label: string; tone: string } | null> = {
  ready: null,
  processing: { label: '处理中', tone: 'processing' },
  needs_retry: { label: '待重试', tone: 'danger' },
  incomplete: { label: '回答不完整', tone: 'warning' },
};

export const SYNC_STATE_META: Record<SyncState, { label: string; tone: string }> = {
  pending: { label: '未同步', tone: 'neutral' },
  syncing: { label: '同步中', tone: 'processing' },
  synced: { label: '已同步', tone: 'success' },
  partial: { label: '部分成功', tone: 'warning' },
  failed: { label: '同步失败', tone: 'danger' },
};

const pad2 = (value: number) => String(value).padStart(2, '0');

/** 按码点截断，省略号不计入上限。 */
export function truncateCodepoints(text: string, max: number): string {
  const chars = Array.from(text);
  return chars.length > max ? `${chars.slice(0, max).join('')}…` : text;
}

export function formatRelativeTime(iso: string | null): string {
  if (!iso) return '—';
  const time = Date.parse(iso);
  if (Number.isNaN(time)) return '—';
  const diff = Date.now() - time;
  const hour = 3_600_000;
  const day = 24 * hour;
  if (diff < 0) return '刚刚';
  if (diff < day) {
    const hours = Math.floor(diff / hour);
    return hours < 1 ? '刚刚' : `${hours} 小时前`;
  }
  const date = new Date(time);
  if (diff < 7 * day) return `${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
}

/** 预览区与讨论记录用绝对时间，不做相对时间。 */
export function formatAbsoluteTime(iso: string | null): string {
  if (!iso) return '时间未知';
  const time = Date.parse(iso);
  if (Number.isNaN(time)) return '时间未知';
  const date = new Date(time);
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())} ${pad2(
    date.getHours(),
  )}:${pad2(date.getMinutes())}`;
}

export function formatDateOnly(iso: string | null): string {
  if (!iso) return '—';
  const time = Date.parse(iso);
  if (Number.isNaN(time)) return '—';
  const date = new Date(time);
  return `${date.getFullYear()}-${pad2(date.getMonth() + 1)}-${pad2(date.getDate())}`;
}

export function joinPlatforms(platforms: string[]): string {
  if (!platforms || platforms.length === 0) return '—';
  return platforms.map(platformLabel).join('、');
}

export function formatCharCount(count: number): string {
  return `${count.toLocaleString('zh-CN')} 字`;
}
