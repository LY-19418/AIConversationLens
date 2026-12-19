/**
 * 文本规范化：只用于本地指纹与去重，不改变上报正文（原文保存，BR-1.7.1）。
 * 与服务端 content_hash 的规范化算法（NFKC → 换行统一 → 去首尾/行尾空白 → 压缩空行）
 * 保持同一思路，但本地只用于比对，不参与契约。
 */

export function normalizeForFingerprint(text: string): string {
  return text
    .normalize('NFKC')
    .replace(/\r\n?/g, '\n')
    .replace(/[ \t]+$/gm, '')
    .replace(/\n{3,}/g, '\n\n')
    .trim();
}

/** 展示用短标题：单行、按码点截断。 */
export function shorten(text: string, maxCodePoints: number): string {
  const chars = Array.from(text.replace(/\s+/g, ' ').trim());
  if (chars.length <= maxCodePoints) return chars.join('');
  return `${chars.slice(0, Math.max(0, maxCodePoints - 1)).join('')}…`;
}

/** 会话标题兜底（BR-2.1：缺失时用「未命名会话」）。 */
export function safeTitle(title: string | null | undefined): string {
  const trimmed = (title ?? '').replace(/\s+/g, ' ').trim();
  if (trimmed.length === 0) return '未命名会话';
  return Array.from(trimmed).slice(0, 255).join('');
}
