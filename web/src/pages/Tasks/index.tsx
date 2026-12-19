import { useMemo, useState } from 'react';
import { useSearchParams } from 'react-router-dom';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import type { JobDetail, JobStatus } from '../../api/types';
import { useJobs } from '../../hooks/useJobs';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { formatAbsoluteTime } from '../../lib/format';
import {
  isJobStatus,
  JOB_STATUS_META,
  JOB_STATUS_ORDER,
  jobStatusMeta,
  jobTypeLabel,
} from '../../lib/jobs';
import { EmptyState, ErrorState, Skeleton } from '../../components/common/States';
import { RefreshIcon } from '../../components/common/Icons';
import { JobDetailDrawer } from '../../components/jobs/JobDetailDrawer';

function TasksSkeleton() {
  return (
    <div className="task-skeleton" aria-hidden="true">
      {Array.from({ length: 5 }, (_, index) => (
        <div className="task-skeleton-row" key={index}>
          <div className="task-skeleton-main">
            <Skeleton width={`${46 - (index % 3) * 6}%`} height={14} />
            <Skeleton width="68%" height={12} />
          </div>
          <Skeleton width="56px" height={20} radius={4} />
        </div>
      ))}
    </div>
  );
}

/** 任务中心（A-18 列表 + A-17 详情 + A-19 重试）。 */
export default function Tasks() {
  const [searchParams] = useSearchParams();
  const [conversationInput, setConversationInput] = useState(
    () => searchParams.get('conversation_id') ?? '',
  );
  const [statuses, setStatuses] = useState<JobStatus[]>(() =>
    Array.from(new Set(searchParams.getAll('status').filter(isJobStatus))),
  );
  const [selectedJobId, setSelectedJobId] = useState<number | null>(null);

  const debouncedConversation = useDebouncedValue(conversationInput.trim(), 300);
  const conversationValid =
    debouncedConversation !== '' &&
    /^\d+$/.test(debouncedConversation) &&
    Number.isSafeInteger(Number(debouncedConversation)) &&
    Number(debouncedConversation) > 0;
  const conversationId = conversationValid ? Number(debouncedConversation) : undefined;
  const conversationInvalid = debouncedConversation !== '' && !conversationValid;

  const query = useJobs({
    conversationId,
    statuses,
    enabled: !conversationInvalid,
  });

  const items = useMemo(() => {
    const seen = new Set<number>();
    const merged: JobDetail[] = [];
    for (const page of query.data?.pages ?? []) {
      for (const job of page.items) {
        if (seen.has(job.id)) continue;
        seen.add(job.id);
        merged.push(job);
      }
    }
    return merged;
  }, [query.data]);

  const total = query.data?.pages[0]?.page.total;
  const filtersActive = conversationInput.trim() !== '' || statuses.length > 0;
  const selectedFallback = selectedJobId !== null ? items.find((job) => job.id === selectedJobId) : undefined;
  const errorCode = query.error instanceof ApiError ? query.error.code : null;
  const resetHint = errorCode === 10005 || errorCode === 10001;

  const toggleStatus = (status: JobStatus) => {
    setStatuses((current) => {
      const next = current.includes(status)
        ? current.filter((item) => item !== status)
        : [...current, status];
      return JOB_STATUS_ORDER.filter((item) => next.includes(item));
    });
  };

  const resetFilters = () => {
    setConversationInput('');
    setStatuses([]);
  };

  return (
    <div className="page page-tasks">
      <header className="page-header">
        <div className="page-head-row">
          <div>
            <h1 className="page-title">任务中心</h1>
            <p className="page-desc">
              查看会话拆分与重新拆分任务的进度。失败或部分成功的任务可以重试，数据来自任务接口。
            </p>
          </div>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => void query.refetch()}
            disabled={query.isFetching || conversationInvalid}
          >
            <RefreshIcon size={14} />
            {query.isFetching ? '刷新中…' : '刷新状态'}
          </button>
        </div>
        <div
          className="page-stats"
          data-testid="tasks-total"
          data-total={total ?? ''}
        >
          {query.isPending ? (
            <span className="muted">任务统计加载中…</span>
          ) : query.isError && items.length === 0 ? (
            <span className="muted">任务统计暂不可用</span>
          ) : (
            <>
              <span>共 {total ?? items.length} 个任务</span>
              <span className="dot" aria-hidden="true">·</span>
              <span>
                {filtersActive
                  ? `已筛选：${[
                      conversationId !== undefined ? `会话 ${conversationId}` : null,
                      statuses.length > 0
                        ? `状态 ${statuses.map((status) => JOB_STATUS_META[status].label).join('、')}`
                        : null,
                    ]
                      .filter(Boolean)
                      .join(' / ')}`
                  : '全部任务'}
              </span>
            </>
          )}
        </div>
      </header>

      <section className="task-filters card" aria-label="筛选任务">
        <div className="task-filter-field">
          <label className="form-label" htmlFor="tasks-conversation-filter">
            会话 ID
          </label>
          <input
            id="tasks-conversation-filter"
            className={`text-input task-conversation-input${conversationInvalid ? ' has-error' : ''}`}
            type="text"
            inputMode="numeric"
            placeholder="例如 7"
            value={conversationInput}
            aria-invalid={conversationInvalid}
            aria-describedby={conversationInvalid ? 'tasks-conversation-error' : undefined}
            onChange={(event) => setConversationInput(event.target.value.replace(/[^\d]/g, ''))}
          />
          {conversationInvalid ? (
            <p className="field-error" id="tasks-conversation-error" role="alert">
              会话 ID 需为正整数。
            </p>
          ) : null}
        </div>

        <div className="task-filter-field task-filter-status" role="group" aria-label="按任务状态筛选">
          <span className="form-label">任务状态（可多选）</span>
          <div className="task-status-chips">
            {JOB_STATUS_ORDER.map((status) => {
              const active = statuses.includes(status);
              const meta = JOB_STATUS_META[status];
              return (
                <button
                  type="button"
                  key={status}
                  className={`filter-chip${active ? ' is-active' : ''}`}
                  aria-pressed={active}
                  onClick={() => toggleStatus(status)}
                  data-status-filter={status}
                >
                  {meta.label}
                </button>
              );
            })}
          </div>
        </div>

        <div className="task-filter-actions">
          <button
            type="button"
            className="btn btn-secondary btn-sm"
            onClick={resetFilters}
            disabled={!filtersActive}
          >
            重置筛选
          </button>
        </div>
      </section>

      <section className="task-list-card card" aria-label="任务列表">
        {query.isPending ? <TasksSkeleton /> : null}

        {query.isError && items.length === 0 ? (
          resetHint ? (
            <ErrorState
              title="筛选条件已失效。"
              message={describeApiError(query.error, 'jobs')}
              onRetry={resetFilters}
              retryLabel="重置筛选"
            />
          ) : (
            <ErrorState
              title="任务列表加载失败。"
              message={describeApiError(query.error, 'jobs')}
              onRetry={() => void query.refetch()}
            />
          )
        ) : null}

        {!query.isPending && !query.isError && !conversationInvalid && items.length === 0 ? (
          filtersActive ? (
            <EmptyState
              title="没有符合筛选条件的任务。"
              description="调整会话 ID 或任务状态，也可以清空筛选重新查看。"
              action={
                <button type="button" className="btn btn-secondary" onClick={resetFilters}>
                  重置筛选
                </button>
              }
            />
          ) : (
            <EmptyState
              title="还没有任务。"
              description="同步会话后，后端会创建拆分任务；任务进度会显示在这里。"
            />
          )
        ) : null}

        {items.length > 0 ? (
          <>
            <ul className="task-list" role="list">
              {items.map((job) => {
                const meta = jobStatusMeta(job.status);
                const errorText = [job.error_code, job.error_message].filter(Boolean).join(' · ');
                const selected = job.id === selectedJobId;
                return (
                  <li key={job.id}>
                    <button
                      type="button"
                      className={`task-row${selected ? ' is-selected' : ''}`}
                      aria-current={selected ? 'true' : undefined}
                      onClick={() => setSelectedJobId(job.id)}
                      data-job-id={job.id}
                      data-job-status={job.status}
                    >
                      <span className="task-row-main">
                        <span className="task-row-title">
                          任务 #{job.id} · {jobTypeLabel(job.job_type)}
                        </span>
                        <span className="task-row-meta">
                          会话 {job.conversation_id} · 尝试 {job.attempt}/{job.max_attempts} · 消息序号{' '}
                          {job.from_seq_no}–{job.to_seq_no} · 创建 {formatAbsoluteTime(job.created_at)}
                        </span>
                        {errorText ? <span className="task-row-error">错误：{errorText}</span> : null}
                      </span>
                      <span className="task-row-side">
                        <span className={`status-badge tone-${meta.tone}`}>{meta.label}</span>
                        {job.can_retry ? <span className="task-retry-hint">可重试</span> : null}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>

            <div className="tasks-footer">
              {query.isFetchingNextPage ? <span className="list-loading">加载中…</span> : null}
              {query.isFetchNextPageError ? (
                <button
                  type="button"
                  className="btn btn-ghost btn-sm"
                  onClick={() => void query.fetchNextPage()}
                >
                  加载失败，点击重试
                </button>
              ) : null}
              {!query.isFetchingNextPage && !query.isFetchNextPageError && query.hasNextPage ? (
                <button
                  type="button"
                  className="btn btn-secondary btn-sm"
                  onClick={() => void query.fetchNextPage()}
                  data-testid="tasks-load-more"
                >
                  加载更多任务
                </button>
              ) : null}
              {!query.hasNextPage && !query.isFetchingNextPage && !query.isFetchNextPageError ? (
                <span className="list-end">已经到底了</span>
              ) : null}
            </div>
          </>
        ) : null}
      </section>

      {selectedJobId !== null ? (
        <JobDetailDrawer
          jobId={selectedJobId}
          fallback={selectedFallback}
          onClose={() => setSelectedJobId(null)}
        />
      ) : null}
    </div>
  );
}
