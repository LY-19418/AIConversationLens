/**
 * chrome.alarms 驱动补传（docs/09 §10.2、§11 第 4 条）。
 * MV3 的 Service Worker 会被回收，重试不能用 setTimeout 作为唯一机制。
 *
 * 两个闹钟分工，避免 `when` 与 `periodInMinutes` 混用：
 * - `acl.flush`：每分钟周期唤醒，兜底补传；
 * - `acl.flush.soon`：一次性、按退避时间尽快唤醒。
 */
import { ALARM_FLUSH, ALARM_FLUSH_SOON } from '../shared/constants';

/** 周期性唤醒：最小 1 分钟（docs/03 3.3 第 2 条）。 */
export const PERIODIC_ALARM_MINUTES = 1;

export function hasAlarmsApi(): boolean {
  return typeof chrome !== 'undefined' && !!chrome.alarms;
}

export async function ensurePeriodicAlarm(): Promise<void> {
  if (!hasAlarmsApi()) return;
  const existing = await chrome.alarms.get(ALARM_FLUSH);
  if (existing?.periodInMinutes === PERIODIC_ALARM_MINUTES) return;
  if (existing) await chrome.alarms.clear(ALARM_FLUSH);
  await chrome.alarms.create(ALARM_FLUSH, { periodInMinutes: PERIODIC_ALARM_MINUTES });
}

/** 让队列尽快醒一次；Chrome 会对过近的 when 做钳制，这里只求「尽快」。 */
export function scheduleQueueWake(delayMs: number): void {
  if (!hasAlarmsApi()) return;
  void chrome.alarms.create(ALARM_FLUSH_SOON, {
    when: Date.now() + Math.max(1000, delayMs),
  });
}

export async function clearQueueAlarms(): Promise<void> {
  if (!hasAlarmsApi()) return;
  await chrome.alarms.clear(ALARM_FLUSH);
  await chrome.alarms.clear(ALARM_FLUSH_SOON);
}
