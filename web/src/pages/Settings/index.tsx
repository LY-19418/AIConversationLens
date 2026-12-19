import { useEffect, useRef, useState } from 'react';
import { Link, useSearchParams } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { DEFAULT_API_BASE, getApiBase, getToken, maskToken, saveApiBase, saveToken } from '../../api/auth';
import { fetchHealthReady } from '../../api/health';
import { fetchCategories } from '../../api/categories';
import { APP_VERSION, USE_MOCK } from '../../config';
import { GearIcon, RefreshIcon } from '../../components/common/Icons';

type TestTone = 'idle' | 'testing' | 'ready' | 'degraded' | 'error';

export default function Settings() {
  const [searchParams] = useSearchParams();
  const reason = searchParams.get('reason');
  const queryClient = useQueryClient();
  const tokenRef = useRef<HTMLInputElement | null>(null);

  const [baseUrl, setBaseUrl] = useState(() => getApiBase() || DEFAULT_API_BASE);
  const [token, setToken] = useState('');
  const [showToken, setShowToken] = useState(false);
  const [tokenHint, setTokenHint] = useState(() => {
    const saved = getToken();
    return saved ? maskToken(saved) : '';
  });
  const [fieldError, setFieldError] = useState('');
  const [saved, setSaved] = useState(false);
  const [testTone, setTestTone] = useState<TestTone>('idle');
  const [testMessage, setTestMessage] = useState('');

  useEffect(() => {
    if (reason === 'auth') tokenRef.current?.focus();
  }, [reason]);

  useEffect(() => {
    if (!saved) return;
    const timer = window.setTimeout(() => setSaved(false), 3000);
    return () => window.clearTimeout(timer);
  }, [saved]);

  const normalizeBase = (): string | null => {
    const trimmed = baseUrl.trim().replace(/\/+$/, '');
    try {
      const url = new URL(trimmed);
      if (url.protocol !== 'http:' && url.protocol !== 'https:') throw new Error('bad protocol');
      return trimmed;
    } catch {
      setFieldError('服务地址需要是完整的 http:// 或 https:// 地址。');
      return null;
    }
  };

  const persist = (): boolean => {
    const normalized = normalizeBase();
    if (!normalized) return false;
    setFieldError('');
    saveApiBase(normalized);
    const trimmedToken = token.trim();
    if (trimmedToken) {
      saveToken(trimmedToken);
      setTokenHint(maskToken(trimmedToken));
      setToken('');
      setShowToken(false);
    }
    setSaved(true);
    void queryClient.invalidateQueries();
    return true;
  };

  const handleSave = () => {
    persist();
  };

  const handleTest = async () => {
    if (USE_MOCK) return;
    if (!persist()) return;
    setTestTone('testing');
    setTestMessage('正在检查服务与令牌…');
    try {
      const health = await fetchHealthReady();
      if (health.status === 'not_ready') {
        setTestTone('error');
        setTestMessage('服务尚未就绪，请确认数据库已连接、迁移已完成。');
        return;
      }
      try {
        await fetchCategories();
        if (health.status === 'degraded') {
          setTestTone('degraded');
          setTestMessage('已连接，但服务处于降级状态（AI 未配置或处理暂停）。');
        } else {
          setTestTone('ready');
          setTestMessage('已连接，数据库正常，令牌可用。');
        }
      } catch (error) {
        setTestTone('error');
        if (error instanceof ApiError && (error.code === 20001 || error.code === 20002)) {
          setTestMessage('令牌不正确，请检查后重试。');
        } else {
          setTestMessage(error instanceof Error ? error.message : '无法验证令牌。');
        }
      }
    } catch (error) {
      setTestTone('error');
      setTestMessage(error instanceof Error ? error.message : '连不上本地服务，请确认服务已启动。');
    }
  };

  return (
    <div className="page page-settings">
      <header className="page-header">
        <h1 className="page-title">设置</h1>
        <p className="page-desc">服务地址与访问令牌只保存在本机浏览器。</p>
      </header>

      {USE_MOCK ? (
        <div className="notice notice-info">
          当前是 Mock 模式：页面数据来自前端契约样例，不会连接后端，令牌也不会用于请求。
        </div>
      ) : null}

      {reason === 'auth' ? (
        <div className="notice notice-warning" role="alert">
          访问令牌缺失或已失效，请填写令牌后保存。
        </div>
      ) : null}

      <section className="card" aria-labelledby="settings-connection">
        <div className="card-head">
          <h2 className="card-title" id="settings-connection">
            服务连接
          </h2>
          <GearIcon size={16} />
        </div>

        <div className="form-row">
          <label className="form-label" htmlFor="api-base">
            服务地址
          </label>
          <input
            id="api-base"
            className="text-input"
            type="url"
            value={baseUrl}
            spellCheck={false}
            onChange={(event) => setBaseUrl(event.target.value)}
            aria-invalid={Boolean(fieldError)}
            aria-describedby={fieldError ? 'api-base-error' : undefined}
          />
        </div>

        <div className="form-row">
          <label className="form-label" htmlFor="api-token">
            访问令牌
          </label>
          <div className="token-input">
            <input
              id="api-token"
              ref={tokenRef}
              className="text-input"
              type={showToken ? 'text' : 'password'}
              value={token}
              autoComplete="off"
              spellCheck={false}
              placeholder={tokenHint ? `已保存 ${tokenHint}，输入新令牌可替换` : '粘贴访问令牌'}
              onChange={(event) => setToken(event.target.value)}
            />
            <button
              type="button"
              className="btn btn-ghost btn-sm"
              onClick={() => setShowToken((value) => !value)}
            >
              {showToken ? '隐藏' : '显示'}
            </button>
          </div>
          <p className="form-hint">
            {tokenHint ? `当前已保存 ${tokenHint}。` : '尚未保存令牌。'}
            令牌只用于访问上面填写的服务地址，不写入 URL，也不打印到日志。
          </p>
        </div>

        {fieldError ? (
          <p className="form-error" id="api-base-error" role="alert">
            {fieldError}
          </p>
        ) : null}

        <div className="form-actions">
          <button type="button" className="btn btn-primary" onClick={handleSave}>
            保存
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void handleTest()}
            disabled={USE_MOCK || testTone === 'testing'}
            title={USE_MOCK ? 'Mock 模式不连接后端' : '先检查服务，再验证令牌'}
          >
            <RefreshIcon size={14} />
            {testTone === 'testing' ? '测试中…' : '测试连接'}
          </button>
          {saved ? <span className="inline-note">已保存</span> : null}
        </div>

        {testTone !== 'idle' && !USE_MOCK ? (
          <p className={`test-result tone-${testTone}`} role="status">
            <span className="status-dot" aria-hidden="true" />
            {testMessage}
          </p>
        ) : null}

        <p className="form-hint muted">
          修改服务地址或令牌后，需要重新测试连接。M1 单用户本地部署，不做账号体系。
        </p>
      </section>

      <section className="card" aria-labelledby="settings-privacy">
        <div className="card-head">
          <h2 className="card-title" id="settings-privacy">
            数据与隐私
          </h2>
        </div>

        <div className="settings-block">
          <h3 className="settings-subtitle">采集与暂停</h3>
          <p>
            采集开关由浏览器扩展控制，本页不能直接开关。暂停后不再读取与上传新消息，已入库内容仍可浏览。
          </p>
          <p className="muted">
            扩展未安装或未开启？安装并开启后，打开 DeepSeek 对话，点工具栏的 Lens 图标即可采集。本页不做运行时探测。
          </p>
        </div>

        <div className="settings-block">
          <h3 className="settings-subtitle">外部模型处理</h3>
          <p>发送：会话标题 + 用户提问 + AI 回答（不含思考过程、图片、附件）。</p>
          <p>发给：外部模型服务商（M1 由后端配置，界面不展示未确认的服务商名称）。</p>
          <p>用途：问题拆分、同题归并、标题与摘要、目录分类。是否用于训练以服务商条款为准。</p>
        </div>

        <div className="settings-block">
          <h3 className="settings-subtitle">删除数据</h3>
          <p>
            按会话、按平台或全部删除数据的入口属于第二批接口（A-21），当前版本未开放。删除不影响 DeepSeek 原平台内容。
          </p>
        </div>
      </section>

      <section className="card" aria-labelledby="settings-about">
        <div className="card-head">
          <h2 className="card-title" id="settings-about">
            关于
          </h2>
        </div>
        <p className="muted">版本 {APP_VERSION} · M1 第一批 · Web 管理端</p>
        <p className="muted">
          问题索引在 <Link to="/">三栏工作台</Link>，采集结果可在 <Link to="/conversations">原始记录</Link> 查看。
        </p>
      </section>
    </div>
  );
}
