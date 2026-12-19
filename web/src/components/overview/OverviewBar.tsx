import { Link } from 'react-router-dom';
import { useOverview } from '../../hooks/useOverview';
import { formatAbsoluteTime } from '../../lib/format';

/** 工作台顶部概览条：所有计数来自 A-20，不在前端按列表推算（03 A-20）。 */
export function OverviewBar() {
  const query = useOverview();
  const data = query.data;
  const updatedAt = query.dataUpdatedAt
    ? new Date(query.dataUpdatedAt).toLocaleTimeString('zh-CN', { hour12: false })
    : null;

  return (
    <section
      className="overview-bar"
      aria-label="数据概览"
      data-testid="overview-bar"
      data-processing={data?.processing_count ?? ''}
      data-needs-retry={data?.needs_retry_count ?? ''}
      data-uncategorized={data?.uncategorized_count ?? ''}
    >
      <div className="overview-items">
        {query.isPending ? <span className="overview-loading">概览加载中…</span> : null}
        {query.isError && !data ? (
          <span className="overview-error" role="alert">
            概览加载失败。
            <button type="button" className="btn btn-ghost btn-sm" onClick={() => void query.refetch()}>
              重试
            </button>
          </span>
        ) : null}
        {data ? (
          <>
            <span className="overview-pair">
              会话 <strong data-testid="overview-conversations">{data.conversation_count}</strong>
            </span>
            <span className="overview-pair">
              问题 <strong data-testid="overview-questions">{data.question_count}</strong>
            </span>
            <Link
              className={`overview-chip${data.processing_count > 0 ? ' is-active' : ''}`}
              to="/tasks?status=queued&status=running"
              title="查看处理中的任务"
            >
              处理中 <strong data-testid="overview-processing">{data.processing_count}</strong>
            </Link>
            <Link
              className={`overview-chip${data.needs_retry_count > 0 ? ' is-warning' : ''}`}
              to="/tasks?status=failed&status=partial"
              title="查看可重试的任务"
            >
              待重试 <strong data-testid="overview-needs-retry">{data.needs_retry_count}</strong>
            </Link>
            <span className={`overview-chip${data.uncategorized_count > 0 ? ' is-neutral' : ''}`}>
              未分类 <strong data-testid="overview-uncategorized">{data.uncategorized_count}</strong>
            </span>
            <span className="overview-chip">
              回答不完整 <strong data-testid="overview-incomplete">{data.incomplete_count}</strong>
            </span>
            <span className={`overview-chip${data.sync_failed_count > 0 ? ' is-danger' : ''}`}>
              同步失败 <strong data-testid="overview-sync-failed">{data.sync_failed_count}</strong>
            </span>
            <span className={`overview-chip${data.sync_partial_count > 0 ? ' is-warning' : ''}`}>
              部分成功 <strong data-testid="overview-sync-partial">{data.sync_partial_count}</strong>
            </span>
            <span className="overview-chip">
              未同步 <strong data-testid="overview-sync-pending">{data.sync_pending_count}</strong>
            </span>
            <span className={`overview-chip${data.sync_syncing_count > 0 ? ' is-active' : ''}`}>
              同步中 <strong data-testid="overview-sync-syncing">{data.sync_syncing_count}</strong>
            </span>
            <span className="overview-synced" title={data.last_synced_at ?? undefined}>
              最近同步 {data.last_synced_at ? formatAbsoluteTime(data.last_synced_at) : '—'}
            </span>
          </>
        ) : null}
      </div>
      <div className="overview-side">
        {updatedAt ? <span className="overview-updated">上次刷新 {updatedAt}</span> : null}
        <button
          type="button"
          className="btn btn-ghost btn-sm overview-refresh"
          onClick={() => void query.refetch()}
          disabled={query.isFetching}
          title="只重新读取概览，不触发同步"
        >
          {query.isFetching ? '刷新中…' : '刷新状态'}
        </button>
      </div>
    </section>
  );
}
