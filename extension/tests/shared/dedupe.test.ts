import { describe, expect, it } from 'vitest';
import {
  dedupeKeyOf,
  dedupeMessages,
  filterAlreadySynced,
  rememberKeys,
} from '../../src/shared/dedupe';
import type { MessageRole } from '../../src/shared/types';

const msg = (role: MessageRole, content: string, platformMessageId: string | null = null) => ({
  role,
  content,
  platformMessageId,
});

describe('本地去重', () => {
  it('有平台 ID 时按 ID + 角色去重', () => {
    const items = [
      msg('user', '同一个问题', 'm-1'),
      msg('user', '同一个问题', 'm-1'),
      msg('assistant', '回答', 'm-2'),
    ];
    const { kept, dropped } = dedupeMessages(items);
    expect(kept).toHaveLength(2);
    expect(dropped[0].reason).toBe('duplicate-key');
    expect(dedupeKeyOf(items[0])).toBe('pm:m-1:user');
  });

  it('无平台 ID 时按内容指纹 + 同内容序号去重', () => {
    const items = [msg('user', '继续'), msg('assistant', '甲'), msg('user', '继续'), msg('assistant', '乙')];
    const { kept, dropped } = dedupeMessages(items);
    expect(kept).toHaveLength(4);
    expect(dropped).toHaveLength(0);
    expect(dedupeKeyOf(items[0], 0)).toMatch(/^h:[0-9a-f]{40}:user:0$/);
  });

  it('重复块（虚拟滚动）只保留一份', () => {
    const items = [
      msg('user', 'A'),
      msg('assistant', 'B'),
      msg('user', 'A'),
      msg('assistant', 'B'),
    ];
    const { kept, dropped } = dedupeMessages(items);
    expect(kept.map((item) => item.content)).toEqual(['A', 'B']);
    expect(dropped).toHaveLength(2);
    expect(dropped.every((item) => item.reason === 'virtual-scroll')).toBe(true);
  });

  it('相邻完全相同的节点视为同一节点渲染两次', () => {
    const items = [msg('user', 'A'), msg('user', 'A'), msg('assistant', 'B')];
    const { kept } = dedupeMessages(items);
    expect(kept).toHaveLength(2);
  });

  it('跨次采集：游标里已有的键被跳过', () => {
    const items = [msg('user', '旧问题'), msg('assistant', '旧回答'), msg('user', '新问题')];
    const first = dedupeMessages(items).kept;
    const keys = rememberKeys([], first.slice(0, 2));

    const { fresh, skipped } = filterAlreadySynced(items, keys);
    expect(skipped).toBe(2);
    expect(fresh.map((item) => item.content)).toEqual(['新问题']);
  });

  it('游标键有上限，且新的同内容序号不会撞号', () => {
    const existing = rememberKeys([], [msg('user', '继续')]);
    const next = rememberKeys(existing, [msg('user', '继续')]);
    expect(existing).toHaveLength(1);
    expect(next).toHaveLength(2);
    expect(next[0]).not.toBe(next[1]);
    expect(rememberKeys(existing, [msg('user', '继续')], 1)).toHaveLength(1);
  });
});
