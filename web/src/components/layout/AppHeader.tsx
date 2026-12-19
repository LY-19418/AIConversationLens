import { useEffect, useState } from 'react';
import { Link, NavLink, useLocation } from 'react-router-dom';
import { useQuery } from '@tanstack/react-query';
import { fetchHealthReady } from '../../api/health';
import { USE_MOCK } from '../../config';
import { GearIcon, HelpIcon, LensIcon } from '../common/Icons';

const NAV_ITEMS = [
  { to: '/', label: '问题索引' },
  { to: '/conversations', label: '原始记录' },
  { to: '/tasks', label: '任务' },
  { to: '/settings', label: '设置' },
];

function ServiceStatus() {
  const health = useQuery({
    queryKey: ['health-ready'],
    queryFn: ({ signal }) => fetchHealthReady(signal),
    enabled: !USE_MOCK,
    refetchInterval: 30_000,
    retry: false,
  });

  if (USE_MOCK) {
    return (
      <span className="mock-pill" title="当前使用 web/src/mocks 的契约数据，未连接后端">
        Mock 数据
      </span>
    );
  }

  let tone = 'checking';
  let label = '检测中';
  if (health.isError) {
    tone = 'down';
    label = '连不上本地服务';
  } else if (health.data?.status === 'ready') {
    tone = 'ready';
    label = `已连接 · ${health.data.db === 'up' ? '数据库正常' : '数据库异常'}`;
  } else if (health.data?.status === 'degraded') {
    tone = 'degraded';
    label = '服务降级';
  }

  return (
    <Link to="/settings" className="service-status" title="打开设置">
      <span className={`status-dot tone-${tone}`} aria-hidden="true" />
      <span>{label}</span>
    </Link>
  );
}

export function AppHeader() {
  const location = useLocation();
  const [helpOpen, setHelpOpen] = useState(false);
  const isQuestionsSection = location.pathname === '/' || location.pathname.startsWith('/questions/');

  useEffect(() => {
    if (!helpOpen) return;
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setHelpOpen(false);
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [helpOpen]);

  return (
    <header className="app-header">
      <Link to="/" className="brand" aria-label="AI Conversation Lens 首页">
        <span className="brand-mark" aria-hidden="true">
          <LensIcon size={20} />
        </span>
        <span className="brand-text">Lens</span>
      </Link>

      <nav className="main-nav" aria-label="主导航">
        {NAV_ITEMS.map((item) => {
          const active =
            item.to === '/' ? isQuestionsSection : location.pathname.startsWith(item.to);
          return (
            <NavLink
              key={item.to}
              to={item.to}
              className={`nav-item${active ? ' is-active' : ''}`}
              aria-current={active ? 'page' : undefined}
            >
              {item.label}
            </NavLink>
          );
        })}
      </nav>

      <div className="header-right">
        <ServiceStatus />
        <div className="help-wrap">
          <button
            type="button"
            className="icon-btn"
            aria-label="帮助"
            aria-expanded={helpOpen}
            title="帮助"
            onClick={() => setHelpOpen((value) => !value)}
          >
            <HelpIcon size={18} />
          </button>
          {helpOpen ? (
            <div className="help-popover" role="dialog" aria-label="帮助">
              <p className="help-title">怎么开始</p>
              <p>采集由浏览器扩展完成：打开 DeepSeek 对话，点工具栏的 Lens 图标即可采集。</p>
              <p className="help-shortcut">
                <kbd>/</kbd> 聚焦搜索 · <kbd>Esc</kbd> 清空搜索
              </p>
            </div>
          ) : null}
        </div>
        <Link to="/settings" className="icon-btn" aria-label="设置" title="设置">
          <GearIcon size={18} />
        </Link>
      </div>
    </header>
  );
}
