/** 估算 Markdown 块渲染后的可见字符数，用于接近 600 字的首屏折叠。 */
function visibleLength(block: string): number {
  return Array.from(
    block
      .replace(/^\s*(`{3,}|~{3,}).*$/gm, '')
      .replace(/^\s*#{1,6}\s*/gm, '')
      .replace(/^\s*[-*+]\s+/gm, '')
      .replace(/^\s*\d+\.\s+/gm, '')
      .replace(/^\s*\|?[\s:|-]+\|?\s*$/gm, '')
      .replace(/\[([^\]]*)\]\([^)]*\)/g, '$1')
      .replace(/[`*_~|]/g, '')
      .replace(/\s+/g, ''),
  ).length;
}

/** 代码围栏或表格：整体保留，不在块内截断结构。 */
function isStructuredBlock(block: string): boolean {
  return /^\s*(```|~~~)/.test(block) || /^\s*\|/.test(block);
}

/** 在标点或空白处收尾，避免把一句话切成半个字。 */
function trimProse(block: string, visibleBudget: number): string {
  const chars = Array.from(block);
  const total = visibleLength(block) || chars.length;
  const ratio = Math.min(1, visibleBudget / total);
  let take = Math.max(80, Math.ceil(chars.length * ratio));
  if (take >= chars.length) return block;

  let cut = take;
  const soft = ['。', '！', '？', '；', '，', '\n', ' '];
  for (let index = take; index > Math.max(40, take - 80); index -= 1) {
    if (soft.includes(chars[index])) {
      cut = index + 1;
      break;
    }
  }
  return `${chars.slice(0, cut).join('').trimEnd()}…`;
}

/**
 * 按 docs/04 的 600 字阈值折叠回答。
 * 默认按 Markdown 块累积；散文块超出阈值时按码点收口，
 * 代码围栏与表格整块保留，避免破坏结构。
 */
export function foldMarkdown(
  markdown: string,
  limit = 600,
): { text: string; folded: boolean; total: number } {
  const total = Array.from(markdown).length;
  if (total <= limit) return { text: markdown, folded: false, total };

  const blocks: string[] = [];
  let current: string[] = [];
  let inFence = false;
  let fenceChar = '';

  for (const line of markdown.split('\n')) {
    const fence = /^\s*(`{3,}|~{3,})/.exec(line);
    if (fence) {
      if (!inFence) {
        inFence = true;
        fenceChar = fence[1][0];
      } else if (fence[1][0] === fenceChar) {
        inFence = false;
      }
    }
    if (!inFence && line.trim() === '') {
      if (current.length > 0) {
        blocks.push(current.join('\n'));
        current = [];
      }
      continue;
    }
    current.push(line);
  }
  if (current.length > 0) blocks.push(current.join('\n'));

  const kept: string[] = [];
  let used = 0;
  let truncated = false;
  for (const block of blocks) {
    const length = visibleLength(block);
    if (kept.length > 0 && used + length > limit) {
      if (isStructuredBlock(block)) {
        // 代码围栏与表格不在块内截断：跨过阈值也整块保留。
        kept.push(block);
      } else {
        const remaining = limit - used;
        if (remaining >= 120) {
          kept.push(trimProse(block, remaining));
          truncated = true;
        }
      }
      break;
    }
    kept.push(block);
    used += length;
    if (used >= limit) break;
  }

  if (kept.length === 0 && blocks.length > 0) {
    const first = blocks[0];
    if (!isStructuredBlock(first)) {
      return { text: trimProse(first, limit), folded: true, total };
    }
    return { text: first, folded: true, total };
  }

  return { text: `${kept.join('\n\n')}${truncated ? '' : '\n\n…'}`, folded: true, total };
}
