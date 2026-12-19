/** 日期 → RFC3339（带本地偏移）。docs/09 §13：传输一律带偏移。 */
export function toRfc3339(date: Date): string {
  const pad = (n: number, width = 2): string => String(Math.abs(n)).padStart(width, '0');
  const offsetMinutes = -date.getTimezoneOffset();
  const sign = offsetMinutes >= 0 ? '+' : '-';
  const offsetHours = Math.floor(Math.abs(offsetMinutes) / 60);
  const offsetMins = Math.abs(offsetMinutes) % 60;
  return (
    `${date.getFullYear()}-${pad(date.getMonth() + 1)}-${pad(date.getDate())}` +
    `T${pad(date.getHours())}:${pad(date.getMinutes())}:${pad(date.getSeconds())}` +
    `${sign}${pad(offsetHours)}:${pad(offsetMins)}`
  );
}

export function nowRfc3339(): string {
  return toRfc3339(new Date());
}

/** 解析页面时间；解析不出来返回 null（不伪造当前时间，docs/09 §13）。 */
export function parsePageTime(input: string | null | undefined): string | null {
  if (!input) return null;
  const text = input.trim();
  if (text.length === 0) return null;

  if (/^\d{10,13}$/.test(text)) {
    const ms = text.length === 13 ? Number(text) : Number(text) * 1000;
    const date = new Date(ms);
    return Number.isNaN(date.getTime()) ? null : toRfc3339(date);
  }

  const parsed = Date.parse(text);
  if (Number.isNaN(parsed)) return null;
  return toRfc3339(new Date(parsed));
}
