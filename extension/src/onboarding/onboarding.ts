/**
 * 首次安装引导（docs/04 8.1、BR-1.3/1.6/1.7）。
 *
 * 关键约束：第 1 步点「同意」之前，不写授权、不读取任何页面、不发任何网络请求。
 * 第 2 步的「测试连接」只问 /health，且只会在同意之后出现。
 */
import './onboarding.css';
import { MSG, type MessageResponse, type TestConnectionResult } from '../shared/messages';
import {
  CONSENT_VERSION,
  DEFAULT_SETTINGS,
  readSettings,
  writeConsent,
  writeSettings,
} from '../shared/storage';
import { writeToken } from '../shared/tokenStore';
type Step = 1 | 2 | 3;

const app = document.getElementById('app')!;

let step: Step = 1;
let serverUrl = DEFAULT_SETTINGS.serverUrl;
let tokenDraft = '';
let providerName = '';
let status: { tone: 'ok' | 'error' | 'muted'; text: string } = { tone: 'muted', text: '' };
let declined = false;

function send<T>(message: { type: string; payload?: unknown }): Promise<MessageResponse<T>> {
  return new Promise((resolve) => {
    chrome.runtime.sendMessage(message, (response: MessageResponse<T> | undefined) => {
      if (chrome.runtime.lastError) {
        resolve({ ok: false, error: chrome.runtime.lastError.message ?? 'RUNTIME_ERROR' });
        return;
      }
      resolve(response ?? { ok: false, error: 'NO_RESPONSE' });
    });
  });
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function render(): void {
  const providerLabel = providerName.trim().length > 0 ? providerName.trim() : '模型服务商';

  if (step === 1) {
    app.innerHTML = `
      <div class="top"><span class="brand">◉ Lens</span><span class="step">第 1 / 3 步</span></div>
      <h1>先把规则说清楚，再开始</h1>

      <div class="card">
        <h2>1. 会采集什么</h2>
        <p>你已登录的 DeepSeek 页面中「已经显示出来」的对话：会话标题、会话链接、你的提问、AI 的回答、消息时间与先后顺序。</p>
        <p>只在你点击采集（或开启自动采集）时读取，仅限当前标签页。</p>
        <p>不读取登录表单、支付表单、账号设置、侧栏广告与输入框草稿。</p>
        <p>不采集思考过程、图片与附件内容；未滚动加载的更早消息不会主动加载。</p>
      </div>

      <div class="card">
        <h2>2. 数据怎么用</h2>
        <p>原始记录保存在你自己配置的服务端，供你按目录浏览与预览。</p>
        <p>除下方说明的模型处理外，不发送到其他地方。</p>
      </div>

      <div class="card">
        <h2>3. 外部模型处理</h2>
        <p>发送什么：会话标题、你的提问、AI 的回答（不含思考过程、图片与附件）。</p>
        <p>发给谁：${escapeHtml(providerLabel)}（具体名称与域名以你在设置里填写的为准）。</p>
        <p>做什么用：问题拆分、同题归并、标题与摘要、目录分类。</p>
        <p>是否用于训练以服务商条款为准。API Key 只保存在服务端，浏览器扩展中不包含。</p>
      </div>

      <div class="card">
        <h2>4. 怎么暂停与删除</h2>
        <p>你可以随时暂停采集，或按会话 / 平台 / 全部数据删除。</p>
        <p>删除不可恢复，且不影响 DeepSeek 原平台内容。</p>
        <p>对话中的密码、密钥、手机号等会被原样保存；本版本不做自动脱敏。</p>
      </div>

      ${status.text ? `<p class="status" data-tone="${status.tone}">${escapeHtml(status.text)}</p>` : ''}

      <div class="actions">
        <button id="decline" type="button">暂不开启</button>
        <div class="right">
          <button id="agree" type="button" class="primary">同意并开启 DeepSeek 采集</button>
        </div>
      </div>
    `;
    document.getElementById('agree')?.addEventListener('click', () => {
      void agree();
    });
    document.getElementById('decline')?.addEventListener('click', () => {
      declined = true;
      step = 3;
      render();
    });
    document.getElementById('agree')?.focus();
    return;
  }

  if (step === 2) {
    app.innerHTML = `
      <div class="top"><span class="brand">◉ Lens</span><span class="step">第 2 / 3 步</span></div>
      <h1>连接你的本地服务</h1>
      <p class="muted">采集到的对话会发送到下面这个地址。服务需要在你自己的电脑上运行。</p>

      <div class="field">
        <label for="server">服务地址</label>
        <input id="server" type="url" value="${escapeHtml(serverUrl)}" placeholder="http://127.0.0.1:8080" />
      </div>
      <div class="field">
        <label for="token">访问令牌</label>
        <input id="token" type="password" value="${escapeHtml(tokenDraft)}" placeholder="与后端 config.yaml 的 auth.extension_token 一致" autocomplete="off" spellcheck="false" />
      </div>
      <div class="field">
        <label for="provider">模型服务商名称（可留空）</label>
        <input id="provider" type="text" value="${escapeHtml(providerName)}" placeholder="用于隐私说明文案" />
      </div>

      <div class="inline">
        <button id="test" type="button">测试连接</button>
        <span class="status" data-tone="${status.tone}">${escapeHtml(status.text)}</span>
      </div>

      <div class="actions">
        <button id="back" type="button">上一步</button>
        <div class="right">
          <button id="skip" type="button">稍后设置</button>
          <button id="save" type="button" class="primary">保存并继续</button>
        </div>
      </div>
    `;

    const serverInput = document.getElementById('server') as HTMLInputElement | null;
    const tokenInput = document.getElementById('token') as HTMLInputElement | null;
    const providerInput = document.getElementById('provider') as HTMLInputElement | null;

    serverInput?.addEventListener('input', () => {
      serverUrl = serverInput.value.trim();
    });
    tokenInput?.addEventListener('input', () => {
      tokenDraft = tokenInput.value;
    });
    providerInput?.addEventListener('input', () => {
      providerName = providerInput.value;
    });

    document.getElementById('back')?.addEventListener('click', () => {
      step = 1;
      render();
    });
    document.getElementById('skip')?.addEventListener('click', () => {
      step = 3;
      render();
    });
    document.getElementById('test')?.addEventListener('click', () => {
      void testConnection();
    });
    document.getElementById('save')?.addEventListener('click', () => {
      void saveConnection();
    });
    return;
  }

  app.innerHTML = `
    <div class="top"><span class="brand">◉ Lens</span><span class="step">第 3 / 3 步</span></div>
    ${
      declined
        ? `<h1>已保持关闭</h1>
           <div class="warn-box">采集保持关闭。之后可以在扩展设置里随时开启。</div>`
        : `<h1>可以开始了</h1>
           <div class="ok-box">已开启 DeepSeek 采集。打开一个 DeepSeek 对话，点右下角浮层即可采集。</div>
           <p class="muted">采集只读取当前页已经显示出来的消息；更早的消息需要你先向上滚动。</p>`
    }
    <div class="actions">
      <div class="right">
        <button id="open-deepseek" type="button" class="primary">打开 DeepSeek</button>
        <button id="done" type="button">完成</button>
      </div>
    </div>
  `;

  document.getElementById('open-deepseek')?.addEventListener('click', () => {
    void chrome.tabs.create({ url: 'https://chat.deepseek.com/' });
  });
  document.getElementById('done')?.addEventListener('click', () => {
    window.close();
  });
}

async function agree(): Promise<void> {
  await writeConsent({
    granted: true,
    version: CONSENT_VERSION,
    grantedAt: new Date().toISOString(),
  });
  await writeSettings({ collectEnabled: { deepseek: true } });
  await send({ type: MSG.SETTINGS_CHANGED });
  step = 2;
  render();
}

async function testConnection(): Promise<void> {
  status = { tone: 'muted', text: '正在测试连接…' };
  const button = document.getElementById('test') as HTMLButtonElement | null;
  if (button) button.disabled = true;

  if (/^https?:\/\//i.test(serverUrl)) {
    await writeSettings({ serverUrl });
  }
  if (tokenDraft.trim().length > 0) await writeToken(tokenDraft);
  await send({ type: MSG.SETTINGS_CHANGED });
  const response = await send<TestConnectionResult>({ type: MSG.TEST_CONNECTION });
  const result = response.data;
  status = result?.ok
    ? { tone: 'ok', text: result.message }
    : { tone: 'error', text: result?.message ?? '连不上本地服务，请确认服务已启动。' };
  if (button) button.disabled = false;
  const line = document.querySelector('.status');
  if (line) {
    line.textContent = status.text;
    (line as HTMLElement).dataset.tone = status.tone;
  }
}

async function saveConnection(): Promise<void> {
  if (!/^https?:\/\//i.test(serverUrl)) {
    status = { tone: 'error', text: '服务地址需要以 http:// 或 https:// 开头' };
    render();
    return;
  }
  await writeSettings({ serverUrl, providerName: providerName.trim() });
  if (tokenDraft.trim().length > 0) await writeToken(tokenDraft);
  await send({ type: MSG.SETTINGS_CHANGED });
  step = 3;
  render();
}

async function init(): Promise<void> {
  const settings = await readSettings();
  serverUrl = settings.serverUrl;
  providerName = settings.providerName;
  // 始终从第 1 步开始，保证从设置页「查看完整隐私说明」进来能看到完整告知。
  // 已经同意过时，重复点「同意」是幂等的。
  render();
}

void init();
