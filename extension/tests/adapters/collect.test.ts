// @vitest-environment jsdom
import { readFileSync } from 'node:fs';
import { join } from 'node:path';
import { describe, expect, it } from 'vitest';
import {
  collectFromDocument,
  isConversationPage,
  readConversation,
  readConversationId,
} from '../../src/adapters/deepseek/collect';
import { ADAPTER_VERSION } from '../../src/adapters/deepseek/selectors';
import { deepSeekAdapter } from '../../src/adapters/deepseek';
import { dedupeMessages } from '../../src/shared/dedupe';

function loadFixture(name: string, path = '/a/chat/s/fixture-conv-0001'): void {
  const file = join(process.cwd(), 'tests', 'fixtures', 'deepseek', name);
  const html = readFileSync(file, 'utf8');
  document.open();
  document.write(html);
  document.close();
  history.pushState({}, '', path);
}

describe('DeepSeek 适配器：collect（DOM 夹具）', () => {
  it('顶部检测只读 scrollTop：距顶 8px 内为 true', () => {
    loadFixture('chat-basic.html');
    const scroller = document.querySelector('[data-testid="chat-scroll"]') as HTMLElement;
    expect(scroller).toBeTruthy();

    scroller.scrollTop = 0;
    expect(deepSeekAdapter.isAtTop(document)).toBe(true);

    scroller.scrollTop = 8;
    expect(deepSeekAdapter.isAtTop(document)).toBe(true);

    scroller.scrollTop = 240;
    expect(deepSeekAdapter.isAtTop(document)).toBe(false);
  });

  it('读到 4 条消息并识别角色', () => {
    loadFixture('chat-basic.html');
    const { messages } = collectFromDocument(document);

    expect(messages).toHaveLength(4);
    expect(messages.map((m) => m.role)).toEqual(['user', 'assistant', 'user', 'assistant']);
    expect(messages[0].content).toBe('Gin 中间件是什么？');
    expect(messages.map((m) => m.domIndex)).toEqual([0, 1, 2, 3]);
  });

  it('保留代码块语言标记、表格与列表结构', () => {
    loadFixture('chat-basic.html');
    const { messages } = collectFromDocument(document);
    const answer = messages[1];

    expect(answer.contentFormat).toBe('markdown');
    expect(answer.content).toContain('```go');
    expect(answer.content).toContain('r.Use(Logger())');
    expect(answer.content).toContain('| 方法 | 作用 |');
    expect(answer.content).toContain('| Next | 继续执行后续处理器 |');
    expect(answer.content).toContain('- 按注册顺序执行');
  });

  it('排除思考过程、复制按钮与附件图片正文', () => {
    loadFixture('chat-basic.html');
    const { messages } = collectFromDocument(document);

    expect(messages[1].content).not.toContain('思考：先解释');
    expect(messages[1].content).not.toContain('复制');
    expect(messages[1].content).toContain('[图片]');
  });

  it('读取平台消息 ID 与消息时间；生成中的回答标记 is_incomplete', () => {
    loadFixture('chat-basic.html');
    const { messages } = collectFromDocument(document);

    expect(messages[0].platformMessageId).toBe('m-1001');
    expect(messages[1].platformMessageId).toBe('m-1002');
    expect(messages[1].messageTime).toContain('2026-12-15T09:00:30');
    expect(messages[3].isIncomplete).toBe(true);
    expect(messages[0].cssPath).toBeTruthy();
    expect(messages[0].textHash).toMatch(/^[0-9a-f]{40}$/);
  });

  it('会话标题与 URL 解析（含 ID 兜底）', () => {
    loadFixture('chat-basic.html');
    const conversation = readConversation(document);

    expect(conversation.title).toBe('Gin 中间件与 GORM 关联查询');
    expect(conversation.platformConversationId).toBe('fixture-conv-0001');
    expect(conversation.url).toContain('/a/chat/s/fixture-conv-0001');
    expect(readConversationId(document)).toBe('fixture-conv-0001');
  });

  it('空白对话页读到 0 条，并判定不是可采集会话页', () => {
    loadFixture('chat-empty.html', '/a/chat/s/empty-1');
    const { messages } = collectFromDocument(document);
    expect(messages).toHaveLength(0);
    expect(isConversationPage(document)).toBe(false);
  });

  it('虚拟滚动的重复节点被本地去重', () => {
    loadFixture('chat-virtual-scroll.html', '/a/chat/s/virtual-1');
    const { messages } = collectFromDocument(document);
    expect(messages).toHaveLength(4);

    const { kept, dropped } = dedupeMessages(messages);
    expect(kept).toHaveLength(2);
    expect(dropped.every((item) => item.reason === 'virtual-scroll')).toBe(true);
    expect(kept.map((m) => m.content)).toEqual(['同一个问题', '同一个回答']);
  });

  it('两次「继续」但回答不同时，只删掉真正重复的那一块', () => {
    loadFixture('chat-repeated.html', '/a/chat/s/repeated-1');
    const { messages } = collectFromDocument(document);
    expect(messages).toHaveLength(6);

    const { kept, dropped } = dedupeMessages(messages);
    // 保留 U1/A1/U2/A2，丢掉与 U2/A2 完全重复的 U3/A3
    expect(kept.map((m) => `${m.role}:${m.content}`)).toEqual([
      'user:继续',
      'assistant:第一段回答',
      'user:继续',
      'assistant:第二段回答',
    ]);
    expect(dropped).toHaveLength(2);
  });

  it('适配器对外接口与版本号一致', () => {
    loadFixture('chat-basic.html');
    expect(deepSeekAdapter.platform).toBe('deepseek');
    expect(deepSeekAdapter.version).toBe(ADAPTER_VERSION);
    expect(deepSeekAdapter.canHandle('https://chat.deepseek.com/a/chat/s/x')).toBe(true);
    expect(deepSeekAdapter.canHandle('https://example.com/a/chat/s/x')).toBe(false);
    expect(deepSeekAdapter.readMessages(document)).toHaveLength(4);
  });
});
