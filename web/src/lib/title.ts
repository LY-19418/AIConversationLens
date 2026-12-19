export const TITLE_MAX_RUNES = 40;

/** 按 Unicode 码点计数，与 Go 的 rune 口径一致（一个汉字、emoji 均算 1）。 */
export function countRunes(text: string): number {
  return Array.from(text).length;
}

export interface ManualTitleValidation {
  trimmed: string;
  count: number;
  error: string | null;
}

/** A-10 人工标题：trim 后 1~40 rune，不含换行，不得纯数字或纯空白。 */
export function validateManualTitle(raw: string): ManualTitleValidation {
  if (/[\r\n]/.test(raw)) {
    return { trimmed: raw.trim(), count: countRunes(raw.trim()), error: '标题不能包含换行。' };
  }
  const trimmed = raw.trim();
  const count = countRunes(trimmed);
  if (count === 0) return { trimmed, count, error: '标题不能为空。' };
  if (count > TITLE_MAX_RUNES) {
    return { trimmed, count, error: '标题最多 40 个字符。' };
  }
  if (/^\p{Nd}+$/u.test(trimmed)) {
    return { trimmed, count, error: '标题不能是纯数字。' };
  }
  return { trimmed, count, error: null };
}
