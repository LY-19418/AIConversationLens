import { useQuery } from '@tanstack/react-query';
import { fetchConversations } from '../../api/conversations';
import { formatAbsoluteTime, formatRelativeTime, platformLabel, SYNC_STATE_META } from '../../lib/format';
import { EmptyState, ErrorState, Skeleton } from '../../components/common/States';
import { RefreshIcon } from '../../components/common/Icons';

function ConversationsSkeleton() {
  return (
    <div className="conversation-skeleton" aria-hidden="true">
      {Array.from({ length: 5 }, (_, index) => (
        <div className="conversation-skeleton-row" key={index}>
          <Skeleton width={`${58 - (index % 3) * 6}%`} height={14} />
          <Skeleton width="42%" height={11} />
        </div>
      ))}
    </div>
  );
}

export default function Conversations() {
  const query = useQuery({
    queryKey: ['conversations'],
    queryFn: ({ signal }) => fetchConversations(signal),
  });

  const summary = query.data?.summary;

  return (
    <div className="page page-conversations">
      <header className="page-header">
        <div className="page-head-row">
          <div>
            <h1 className="page-title">原始记录</h1>
            <p className="page-desc">
              采集到的 DeepSeek 会话原文。问题索引之外，按会话查找。
            </p>
          </div>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void query.refetch()}
            disabled={query.isFetching}
          >
            <RefreshIcon size={14} />
            {query.isFetching ? '刷新中…' : '刷新状态'}
          </button>
        </div>
        <div className="page-stats">
          {summary ? (
            <>
              <span>共 {summary.total}</span>
              <span className="dot" aria-hidden="true">·</span>
              <span>失败 {summary.sync_failed}</span>
              <span className="dot" aria-hidden="true">·</span>
              <span>部分成功 {summary.sync_partial}</span>
              <span className="dot" aria-hidden="true">·</span>
              <span>处理中 {summary.processing}</span>
            </>
          ) : (
            <span className="muted">统计数据加载中</span>
          )}
        </div>
        <p className="page-note">
          第一批为只读最小版：会话详情、筛选与删除在第二批开放。刷新状态只重新读取，不触发采集。
        </p>
      </header>

      {summary && summary.sync_failed > 0 ? (
        <div className="notice notice-warning">
          {summary.sync_failed} 个会话同步失败。请在 DeepSeek 页面通过扩展重新采集。
        </div>
      ) : null}

      {query.isPending ? <ConversationsSkeleton /> : null}

      {query.isError ? (
        <ErrorState
          title="会话列表加载失败。"
          message={query.error instanceof Error ? query.error.message : undefined}
          onRetry={() => void query.refetch()}
        />
      ) : null}

      {query.data && query.data.items.length === 0 ? (
        <EmptyState
          title="还没有采集到会话。"
          description="采集由浏览器扩展完成。打开 DeepSeek 对话，点工具栏的 Lens 图标即可采集。"
        />
      ) : null}

      {query.data && query.data.items.length > 0 ? (
        <ul className="conversation-list" role="list">
          {query.data.items.map((item) => {
            const sync = SYNC_STATE_META[item.sync_state];
            return (
              <li className="conversation-row" key={item.id}>
                <div className="conversation-main">
                  <span className="conversation-title" title={item.title}>
                    {item.title || '未命名会话'}
                  </span>
                  <span className="conversation-meta">
                    {platformLabel(item.platform)} · {item.message_count} 条 · {item.question_count} 个问题 ·
                    最近同步 {item.last_synced_at ? formatAbsoluteTime(item.last_synced_at) : '—'} · 最后消息{' '}
                    {formatRelativeTime(item.last_message_at)}
                  </span>
                </div>
                <span className={`sync-badge tone-${sync.tone}`}>{sync.label}</span>
              </li>
            );
          })}
        </ul>
      ) : null}
    </div>
  );
}
