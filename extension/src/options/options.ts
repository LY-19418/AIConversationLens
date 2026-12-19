/**
 * 设置页（docs/04 8.4）。
 * Options 是允许持有 Token 的两个位置之一（另一个是 Background）；
 * Token 只写 chrome.storage.local 的专用键，不回显完整值、不进日志。
 */
import './options.css';
import { MSG, type MessageResponse, type TestConnectionResult } from '../shared/messages';
import {
  CONSENT_VERSION,
  readConsent,
  readSettings,
  writeConsent,
  writeSettings,
  type ExtensionSettings,
} from '../shared/storage';
import { clearToken, hasToken, writeToken } from '../shared/tokenStore';
import { DEFAULT_CLIENT_VERSION } from '../shared/constants';

const app = document.getElementById('app')!;

let settings: ExtensionSettings | null = null;
/** 只保存用户新输入的令牌；已保存的令牌不回显（docs/04 8.4）。 */
let tokenDraft = '';
let tokenConfigured = false;
let tokenVisible = false;
let status: { tone: 'ok' | 'error' | 'muted'; text: string } = {
  tone: 'muted',
  text: '尚未测试连接',
};
let confirmPlatform = false;
let confirmAuto = false;
let confirmClearLocal = false;
let confirmConsent = false;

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

/** 模型服务商的 API Key 常以 sk- 开头，填到访问令牌栏必然 401。 */
const PROVIDER_KEY_HINT = '这看起来是模型服务商的 API Key，不是扩展访问令牌。请填写后端 auth.extension_token 的值。';

function looksLikeProviderKey(value: string): boolean {
  return /^sk-/i.test(value.trim());
}

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, '&amp;')
    .replace(/</g, '&lt;')
    .replace(/>/g, '&gt;')
    .replace(/"/g, '&quot;');
}

function render(): void {
  if (!settings) {
    app.textContent = '正在读取设置…';
    return;
  }

  const s = settings;
  const providerLabel = s.providerName.trim().length > 0 ? s.providerName.trim() : '模型服务商';

  app.innerHTML = `
    <h1>◉ Lens 设置</h1>

    <section>
      <h2>服务连接</h2>
      <div class="field">
        <label for="server-url">服务地址</label>
        <div class="inline">
          <input id="server-url" type="url" value="${escapeHtml(s.serverUrl)}" placeholder="http://127.0.0.1:8080" />
          <button id="test-connection" type="button">测试连接</button>
        </div>
      </div>
      <div class="field">
        <label for="token">访问令牌</label>
        <div class="inline">
          <input id="token" type="${tokenVisible ? 'text' : 'password'}" value="${escapeHtml(tokenDraft)}" placeholder="${tokenConfigured ? '已保存，留空表示不修改' : '与后端 config.yaml 的 auth.extension_token 一致'}" autocomplete="off" spellcheck="false" />
          <button id="toggle-token" type="button" ${tokenDraft.length === 0 ? 'disabled' : ''}>${tokenVisible ? '隐藏' : '显示'}</button>
          <button id="clear-token" type="button" class="danger" ${tokenConfigured ? '' : 'disabled'}>清除</button>
        </div>
        <p class="muted">这是本地访问口令（默认 dev-token），不是模型服务商的 API Key（通常以 sk- 开头）。</p>
        <p class="muted">令牌只保存在扩展内部，页面脚本读不到；采集请求只由后台发送。</p>
      </div>
      <div class="row">
        <span class="status" data-tone="${status.tone}">${escapeHtml(status.text)}</span>
        <button id="save" type="button" class="primary">保存</button>
      </div>
    </section>

    <section>
      <h2>采集</h2>
      <div class="row">
        <span class="label">
          <span>DeepSeek 采集</span>
          <span>关闭后不读取页面，已采集内容不受影响</span>
        </span>
        <label class="switch">
          <input type="checkbox" id="collect-deepseek" ${s.collectEnabled.deepseek ? 'checked' : ''} aria-label="DeepSeek 采集" />
          <span></span>
        </label>
      </div>
      <div class="row">
        <span class="label">
          <span>自动采集</span>
          <span>停止输入约 2 秒后同步当前标签页的新消息</span>
        </span>
        <label class="switch">
          <input type="checkbox" id="auto-collect" ${s.autoCollect ? 'checked' : ''} aria-label="自动采集" />
          <span></span>
        </label>
      </div>
      <div class="row">
        <span class="label">
          <span>暂停全部采集</span>
          <span>只停止新数据，不删除已有内容</span>
        </span>
        <label class="switch">
          <input type="checkbox" id="paused" ${s.paused ? 'checked' : ''} aria-label="暂停全部采集" />
          <span></span>
        </label>
      </div>
    </section>

    <section>
      <h2>数据与隐私</h2>
      <div class="field">
        <label for="provider">模型服务商名称（用于隐私说明，可留空）</label>
        <input id="provider" type="text" value="${escapeHtml(s.providerName)}" placeholder="例如：某模型服务商" />
      </div>
      <p class="muted">
        会话标题、你的提问与 AI 的回答会发送给${escapeHtml(providerLabel)}，用于问题拆分、同题归并、标题与摘要、目录分类；
        不发送思考过程、图片与附件。是否用于训练以服务商条款为准。
      </p>
      <p class="muted">
        对话中的密码、密钥、手机号等内容会被原样保存（不自动脱敏）。你可以随时暂停采集，或删除数据。
      </p>
      <div class="inline">
        <button id="view-privacy" type="button">查看完整隐私说明</button>
        <button id="open-web" type="button">打开 Web 管理端删除数据</button>
      </div>
      <div class="panel" id="clear-panel" ${confirmClearLocal ? '' : 'hidden'} data-tone="danger">
        <strong>清空本地待同步数据？</strong>
        <p>会删除本扩展里还没发出去的批次与会话游标；服务端已保存的数据不受影响。此操作不可撤销。</p>
        <div class="inline">
          <button id="clear-confirm" type="button" class="danger">确认清空</button>
          <button id="clear-cancel" type="button">取消</button>
        </div>
      </div>
      <div class="inline">
        <button id="clear-local" type="button" class="danger">清空本地待同步数据</button>
      </div>
      <p class="foot">删除服务端数据（按会话 / 平台 / 全部）集中在 Web 管理端，避免两处确认逻辑不一致。</p>
    </section>

    <section>
      <h2>关于</h2>
      <p class="muted">版本 ${DEFAULT_CLIENT_VERSION} · 隐私告知版本 ${CONSENT_VERSION}</p>
      <p class="foot">
        页面结构被 DeepSeek 更新后可能读不到消息。遇到这种情况，请在 DeepSeek 页面的浮层点「反馈问题」，
        并把当时页面上的提示一起记录下来。
      </p>
    </section>

    <div class="modal" id="platform-modal" ${confirmPlatform ? '' : 'hidden'}>
      <div class="card" role="dialog" aria-modal="true" aria-labelledby="platform-modal-title">
        <h2 id="platform-modal-title">开启 DeepSeek 采集？</h2>
        <p>会读取当前 DeepSeek 页面中已经显示出来的对话内容，保存到你自己配置的本地服务；
           为拆分、归并、标题摘要与分类，部分内容会发送给${escapeHtml(providerLabel)}。</p>
        <p>你可以随时暂停，或删除会话 / 平台 / 全部数据；删除不影响 DeepSeek 原平台内容。</p>
        <div class="actions">
          <button id="platform-cancel" type="button">取消</button>
          <button id="platform-confirm" type="button" class="primary">开启采集</button>
        </div>
      </div>
    </div>

    <div class="modal" id="auto-modal" ${confirmAuto ? '' : 'hidden'}>
      <div class="card" role="dialog" aria-modal="true" aria-labelledby="auto-modal-title">
        <h2 id="auto-modal-title">开启自动采集？</h2>
        <p>开启后，你在这个 DeepSeek 标签页的新消息会在停止输入约 2 秒后自动同步。你仍然可以随时暂停。</p>
        <div class="actions">
          <button id="auto-cancel" type="button">取消</button>
          <button id="auto-confirm" type="button" class="primary">开启自动采集</button>
        </div>
      </div>
    </div>

    <div class="modal" id="consent-modal" ${confirmConsent ? '' : 'hidden'}>
      <div class="card" role="dialog" aria-modal="true" aria-labelledby="consent-modal-title">
        <h2 id="consent-modal-title">同意采集规则？</h2>
        <p>当前隐私告知版本尚未同意。同意后才会读取 DeepSeek 页面并同步到本地服务。</p>
        <div class="actions">
          <button id="consent-cancel" type="button">取消</button>
          <button id="consent-confirm" type="button" class="primary">同意并开启</button>
        </div>
      </div>
    </div>
  `;

  bind();
}

function bind(): void {
  const $ = <T extends HTMLElement>(id: string): T | null => document.getElementById(id) as T | null;

  $('server-url')?.addEventListener('input', (event) => {
    if (settings) settings.serverUrl = (event.target as HTMLInputElement).value.trim();
  });

  $('token')?.addEventListener('input', (event) => {
    tokenDraft = (event.target as HTMLInputElement).value;
  });

  $('provider')?.addEventListener('input', (event) => {
    if (settings) settings.providerName = (event.target as HTMLInputElement).value;
  });

  $('toggle-token')?.addEventListener('click', () => {
    tokenVisible = !tokenVisible;
    render();
  });

  $('clear-token')?.addEventListener('click', () => {
    void (async () => {
      await clearToken();
      tokenDraft = '';
      tokenConfigured = false;
      status = { tone: 'muted', text: '令牌已清除' };
      render();
    })();
  });

  $('test-connection')?.addEventListener('click', () => {
    void (async () => {
      const button = $<HTMLButtonElement>('test-connection');
      if (button) button.disabled = true;
      status = { tone: 'muted', text: '正在测试连接…' };
      const line = document.querySelector('.status');
      if (line) line.textContent = status.text;

      // 先把当前输入落盘，再做健康检查，避免测的还是旧地址
      const urlInput = $<HTMLInputElement>('server-url');
      const candidateUrl = urlInput?.value.trim() ?? settings?.serverUrl ?? '';
      if (/^https?:\/\//i.test(candidateUrl)) {
        await writeSettings({ serverUrl: candidateUrl });
      }
      if (tokenDraft.length > 0 && looksLikeProviderKey(tokenDraft)) {
        status = { tone: 'error', text: PROVIDER_KEY_HINT };
        render();
        return;
      }
      if (tokenDraft.length > 0) await writeToken(tokenDraft);

      const response = await send<TestConnectionResult>({ type: MSG.TEST_CONNECTION });
      const result = response.data;
      status = result?.ok
        ? { tone: 'ok', text: result.message }
        : { tone: 'error', text: result?.message ?? '连不上本地服务，请确认服务已启动。' };
      if (button) button.disabled = false;
      const lineAfter = document.querySelector('.status');
      if (lineAfter) {
        lineAfter.textContent = status.text;
        (lineAfter as HTMLElement).dataset.tone = status.tone;
      }
    })();
  });

  $('save')?.addEventListener('click', () => {
    void (async () => {
      if (!settings) return;
      const urlInput = $<HTMLInputElement>('server-url');
      if (urlInput) settings.serverUrl = urlInput.value.trim();
      const providerInput = $<HTMLInputElement>('provider');
      if (providerInput) settings.providerName = providerInput.value.trim();

      if (!/^https?:\/\//i.test(settings.serverUrl)) {
        status = { tone: 'error', text: '服务地址需要以 http:// 或 https:// 开头' };
        render();
        return;
      }

      await writeSettings({
        serverUrl: settings.serverUrl,
        providerName: settings.providerName,
      });

      if (tokenDraft.length > 0 && looksLikeProviderKey(tokenDraft)) {
        status = { tone: 'error', text: PROVIDER_KEY_HINT };
        render();
        return;
      }

      if (tokenDraft.length > 0) {
        await writeToken(tokenDraft);
        tokenConfigured = true;
      }
      await send({ type: MSG.SETTINGS_CHANGED });
      tokenDraft = '';
      // 保存后立刻验证一次令牌，避免「已保存」但同步一直 401
      status = { tone: 'muted', text: '已保存，正在验证连接…' };
      await load();
      const response = await send<TestConnectionResult>({ type: MSG.TEST_CONNECTION });
      const result = response.data;
      status = result?.ok
        ? { tone: 'ok', text: result.message }
        : { tone: 'error', text: result?.message ?? '连不上本地服务，请确认服务已启动。' };
      render();
    })();
  });

  $('collect-deepseek')?.addEventListener('change', (event) => {
    const input = event.target as HTMLInputElement;
    if (!input.checked) {
      void (async () => {
        await writeSettings({ collectEnabled: { deepseek: false } });
        await send({ type: MSG.SETTINGS_CHANGED });
        await load();
      })();
      return;
    }

    void (async () => {
      const consent = await readConsent();
      if (!consent.granted || consent.version !== CONSENT_VERSION) {
        confirmConsent = true;
        render();
        return;
      }
      confirmPlatform = true;
      render();
    })();
  });

  $('auto-collect')?.addEventListener('change', (event) => {
    const input = event.target as HTMLInputElement;
    if (input.checked) {
      confirmAuto = true;
      render();
      return;
    }
    void (async () => {
      await writeSettings({ autoCollect: false });
      await send({ type: MSG.SETTINGS_CHANGED });
      await load();
    })();
  });

  $('paused')?.addEventListener('change', (event) => {
    const input = event.target as HTMLInputElement;
    void (async () => {
      await writeSettings({ paused: input.checked });
      await send({ type: MSG.SETTINGS_CHANGED });
      await load();
    })();
  });

  $('view-privacy')?.addEventListener('click', () => {
    void chrome.tabs.create({ url: chrome.runtime.getURL('onboarding.html') });
  });

  $('open-web')?.addEventListener('click', () => {
    if (settings) void chrome.tabs.create({ url: settings.webUrl });
  });

  $('clear-local')?.addEventListener('click', () => {
    confirmClearLocal = true;
    render();
  });

  $('clear-cancel')?.addEventListener('click', () => {
    confirmClearLocal = false;
    render();
  });

  $('clear-confirm')?.addEventListener('click', () => {
    void (async () => {
      await send({ type: MSG.CLEAR_LOCAL_DATA });
      confirmClearLocal = false;
      status = { tone: 'ok', text: '本地待同步数据已清空' };
      await load();
    })();
  });

  $('platform-confirm')?.addEventListener('click', () => {
    void (async () => {
      confirmPlatform = false;
      await writeSettings({ collectEnabled: { deepseek: true } });
      await send({ type: MSG.SETTINGS_CHANGED });
      await load();
    })();
  });

  $('platform-cancel')?.addEventListener('click', () => {
    confirmPlatform = false;
    render();
  });

  $('auto-confirm')?.addEventListener('click', () => {
    void (async () => {
      confirmAuto = false;
      await writeSettings({ autoCollect: true });
      await send({ type: MSG.SETTINGS_CHANGED });
      await load();
    })();
  });

  $('auto-cancel')?.addEventListener('click', () => {
    confirmAuto = false;
    render();
  });

  $('consent-confirm')?.addEventListener('click', () => {
    void (async () => {
      confirmConsent = false;
      await writeConsent({
        granted: true,
        version: CONSENT_VERSION,
        grantedAt: new Date().toISOString(),
      });
      confirmPlatform = true;
      render();
    })();
  });

  $('consent-cancel')?.addEventListener('click', () => {
    confirmConsent = false;
    render();
  });
}

async function load(): Promise<void> {
  settings = await readSettings();
  tokenConfigured = await hasToken();
  if (!tokenConfigured && status.tone === 'muted' && status.text === '尚未测试连接') {
    status = { tone: 'muted', text: '尚未填写访问令牌' };
  }
  render();
}

void load();
