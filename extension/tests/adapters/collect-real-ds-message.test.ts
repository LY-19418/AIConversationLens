// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
  collectFromDocument,
  collectMessageNodes,
} from '../../src/adapters/deepseek/collect';
import { deepSeekAdapter } from '../../src/adapters/deepseek';
import { ADAPTER_VERSION } from '../../src/adapters/deepseek/selectors';
import { dedupeMessages } from '../../src/shared/dedupe';

function loadFixture(name: string): void {
  const file = join(process.cwd(), 'tests', 'fixtures', 'deepseek', name);
  const html = readFileSync(file, 'utf8');
  document.open();
  document.write(html);
  document.close();
  history.pushState({}, '', '/a/chat/s/real-ds-message');
}

describe('DeepSeek 真实 .ds-message 采集', () => {
  it('真实页面样例采集 4 条，角色与正文长度正确', () => {
    loadFixture('chat-real-ds-message.html');

    const { messages } = collectFromDocument(document);

    expect(messages).toHaveLength(4);
    expect(messages.map((message) => message.role)).toEqual([
      'user',
      'assistant',
      'user',
      'assistant',
    ]);

    expect(messages[0].content).toHaveLength(25);
    expect(messages[1].content).toHaveLength(1390);
    expect(messages[2].content).toHaveLength(25);
    expect(messages[3].content).toHaveLength(1333);

    expect(messages[0].content).toContain('用户问题一');
    expect(messages[1].content).toContain('回答一：');
    expect(messages[3].content).toContain('答二：');
    expect(messages[1].contentFormat).toBe('markdown');
    expect(messages[0].contentFormat).toBe('text');
  });

  it('父容器带旧候选类时不会吞掉 .ds-message', () => {
    loadFixture('chat-real-ds-message.html');

    const nodes = collectMessageNodes(document);

    // 5 个 .ds-message，其中 1 个角色未知；父容器 chat-message 不能被算进来。
    expect(nodes).toHaveLength(5);
    expect(nodes.every((node) => node.classList.contains('ds-message'))).toBe(true);
    expect(nodes.every((node) => !node.classList.contains('chat-message'))).toBe(true);
  });

  it('推荐卡片与系统提示不会进入消息数组', () => {
    loadFixture('chat-real-ds-message.html');

    const { messages } = collectFromDocument(document);
    const allText = messages.map((message) => message.content).join('\n');

    expect(allText).not.toContain('推荐卡片');
    expect(allText).not.toContain('系统提示');
  });

  it('缺少角色标记的 .ds-message 不被猜成 user 或 assistant', () => {
    loadFixture('chat-real-ds-message.html');

    const { messages } = collectFromDocument(document);
    const allText = messages.map((message) => message.content).join('\n');

    expect(messages).toHaveLength(4);
    expect(allText).not.toContain('未知角色节点');
  });

  it('嵌套 .ds-message 只保留外层，不重复生成', () => {
    document.body.innerHTML = `
      <div class="ds-message _63c77b1" id="outer">
        <div class="ds-markdown">外层回答</div>
        <div class="ds-message _63c77b1" id="inner">
          <div class="ds-markdown">内层回答</div>
        </div>
      </div>
    `;

    expect(collectMessageNodes(document)).toHaveLength(2);

    const { messages } = collectFromDocument(document);
    expect(messages).toHaveLength(1);
    expect(messages[0].role).toBe('assistant');
    expect(messages[0].content).toBe('外层回答');
  });

  it('相邻重复节点在本地去重后只剩一条', () => {
    document.body.innerHTML = `
      <div class="ds-message d29f3d7d"><div>重复问题</div></div>
      <div class="ds-message d29f3d7d"><div>重复问题</div></div>
      <div class="ds-message _63c77b1"><div class="ds-markdown">回答</div></div>
    `;

    const { messages } = collectFromDocument(document);
    expect(messages).toHaveLength(3);

    const { kept } = dedupeMessages(messages);
    expect(kept).toHaveLength(2);
    expect(kept.map((message) => message.role)).toEqual(['user', 'assistant']);
  });

  it('用户消息里即使出现 .ds-markdown 也仍判为 user', () => {
    document.body.innerHTML = `
      <div class="ds-message d29f3d7d">
        <div class="ds-markdown">用户粘贴的代码块说明</div>
      </div>
      <div class="ds-message _63c77b1">
        <div class="ds-markdown">AI 回答</div>
      </div>
    `;

    const { messages } = collectFromDocument(document);
    expect(messages.map((message) => message.role)).toEqual(['user', 'assistant']);
  });

  it('Adapter 版本升级到 ds-1.0.1', () => {
    expect(ADAPTER_VERSION).toBe('ds-1.0.1');
    expect(deepSeekAdapter.version).toBe('ds-1.0.1');
  });
});
