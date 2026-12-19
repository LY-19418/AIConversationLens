import { useEffect, useRef, useState, type ReactNode } from 'react';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import { retryJob } from '../../api/jobs';
import type { JobDetail } from '../../api/types';
import { useJob } from '../../hooks/useJobs';
import { formatAbsoluteTime } from '../../lib/format';
import { formatDuration, jobErrorHint, jobStatusMeta, jobTypeLabel } from '../../lib/jobs';
import { CloseIcon, RefreshIcon } from '../common/Icons';
import { ErrorState, Skeleton } from '../common/States';

function valueOrDash(value: string | number | null | undefined): string {
  if (value === null || value === undefined || value === '') return '—';
  return String(value);
}

function retryDisabledHint(job: JobDetail): string {
  if (job.status === 'queued' || job.status === 'running') return '任务正在处理中，完成后会自动刷新。';
  if (job.status === 'succeeded') return '任务已完成，无需重试。';
  return '当前状态不可重试，只有失败或部分成功的任务可以重试。';
}

function DrawerSkeleton() {
  return (
    <div className="job-drawer-skeleton" aria-hidden="true">
      <Skeleton width="46%" height={22} />
      <Skeleton width="72%" height={14} />
      {Array.from({ length: 8 }, (_, index) => (
        <div className="job-drawer-skeleton-row" key={index}>
          <Skeleton width="26%" height={12} />
          <Skeleton width={`${52 - (index % 3) * 8}%`} height={12} />
        </div>
      ))}
    </div>
  );
}

/** 任务详情抽屉：数据来自 A-17，重试调用 A-19（queued/running 幂等，409/30013 按接口提示）。 */
export function JobDetailDrawer({
  jobId,
  fallback,
  onClose,
}: {
  jobId: number;
  fallback?: JobDetail;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const detailQuery = useJob(jobId);
  const job = detailQuery.data ?? fallback;
  const closeButtonRef = useRef<HTMLButtonElement | null>(null);
  const retryingRef = useRef(false);
  const [retrying, setRetrying] = useState(false);
  const [retryNotice, setRetryNotice] = useState<{ tone: 'success' | 'info'; message: string } | null>(
    null,
  );
  const [retryError, setRetryError] = useState<string | null>(null);

  useEffect(() => {
    closeButtonRef.current?.focus();
  }, [jobId]);

  useEffect(() => {
    setRetryNotice(null);
    setRetryError(null);
    retryingRef.current = false;
    setRetrying(false);
  }, [jobId]);

  // 任务进入终态后收起“已重新加入队列”提示，改为展示当前状态说明。
  useEffect(() => {
    if (!retryNotice || !job) return;
    if (job.status !== 'queued' && job.status !== 'running') setRetryNotice(null);
  }, [job, retryNotice]);

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose();
    };
    window.addEventListener('keydown', onKeyDown);
    return () => window.removeEventListener('keydown', onKeyDown);
  }, [onClose]);

  const handleRetry = async () => {
    if (!job || !job.can_retry || retryingRef.current) return;
    retryingRef.current = true;
    setRetrying(true);
    setRetryError(null);
    setRetryNotice(null);
    try {
      const data = await retryJob(job.id);
      queryClient.setQueryData(['job', jobId], data.job);
      setRetryNotice(
        data.idempotent
          ? { tone: 'info', message: '任务已在队列中，本次未重复提交。' }
          : { tone: 'success', message: '已重新加入队列，后台会很快处理。' },
      );
      void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      void queryClient.invalidateQueries({ queryKey: ['overview'] });
    } catch (error) {
      setRetryError(describeApiError(error, 'retry'));
      const code = error instanceof ApiError ? error.code : null;
      if (code === 30012) {
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      }
      if (code === 30012 || code === 30013) {
        void detailQuery.refetch();
        void queryClient.invalidateQueries({ queryKey: ['jobs'] });
      }
    } finally {
      retryingRef.current = false;
      setRetrying(false);
    }
  };

  const meta = job ? jobStatusMeta(job.status) : null;
  const errorHint = job ? jobErrorHint(job.error_code) : null;

  const fields: { key: string; label: string; value: ReactNode }[] = job
    ? [
        { key: 'id', label: '任务 ID（id）', value: job.id },
        { key: 'conversation_id', label: '会话 ID（conversation_id）', value: job.conversation_id },
        {
          key: 'job_type',
          label: '任务类型（job_type）',
          value: `${jobTypeLabel(job.job_type)}（${job.job_type}）`,
        },
        {
          key: 'status',
          label: '状态（status）',
          value: `${jobStatusMeta(job.status).label}（${job.status}）`,
        },
        {
          key: 'attempt',
          label: '尝试次数（attempt / max_attempts）',
          value: `${job.attempt} / ${job.max_attempts}`,
        },
        {
          key: 'seq',
          label: '消息序号区间（from_seq_no – to_seq_no）',
          value: `${job.from_seq_no} – ${job.to_seq_no}`,
        },
        {
          key: 'error_code',
          label: '错误码（error_code）',
          value: job.error_code ? `${job.error_code}${errorHint ? ` · ${errorHint}` : ''}` : '—',
        },
        {
          key: 'error_message',
          label: '错误信息（error_message）',
          value: valueOrDash(job.error_message),
        },
        { key: 'provider', label: '提供方（provider）', value: valueOrDash(job.provider) },
        { key: 'model', label: '模型（model）', value: valueOrDash(job.model) },
        {
          key: 'prompt_version',
          label: '提示词版本（prompt_version）',
          value: valueOrDash(job.prompt_version),
        },
        {
          key: 'skill_version',
          label: '技能版本（skill_version）',
          value: valueOrDash(job.skill_version),
        },
        {
          key: 'created_at',
          label: '创建时间（created_at）',
          value: (
            <span title={job.created_at}>{formatAbsoluteTime(job.created_at)}</span>
          ),
        },
        {
          key: 'started_at',
          label: '开始时间（started_at）',
          value: job.started_at ? (
            <span title={job.started_at}>{formatAbsoluteTime(job.started_at)}</span>
          ) : (
            '—'
          ),
        },
        {
          key: 'finished_at',
          label: '结束时间（finished_at）',
          value: job.finished_at ? (
            <span title={job.finished_at}>{formatAbsoluteTime(job.finished_at)}</span>
          ) : (
            '—'
          ),
        },
        {
          key: 'duration_ms',
          label: '耗时（duration_ms）',
          value: job.duration_ms === null ? '—' : `${formatDuration(job.duration_ms)}（${job.duration_ms} ms）`,
        },
        {
          key: 'can_retry',
          label: '可重试（can_retry）',
          value: job.can_retry ? '是（true）' : '否（false）',
        },
      ]
    : [];

  const statsEntries =
    job && job.stats && typeof job.stats === 'object' ? Object.entries(job.stats) : [];

  return (
    <>
      <div className="drawer-overlay job-drawer-overlay" onClick={onClose} aria-hidden="true" />
      <aside
        className="job-drawer"
        role="dialog"
        aria-modal="true"
        aria-label={`任务详情 #${jobId}`}
        data-testid="job-detail-drawer"
        data-job-id={job?.id ?? jobId}
        data-job-status={job?.status ?? ''}
      >
        <header className="job-drawer-head">
          <div className="job-drawer-head-text">
            <p className="job-drawer-eyebrow">任务详情</p>
            <h2 className="job-drawer-title">任务 #{job?.id ?? jobId}</h2>
          </div>
          <button
            ref={closeButtonRef}
            type="button"
            className="icon-btn"
            aria-label="关闭任务详情"
            title="关闭"
            onClick={onClose}
          >
            <CloseIcon size={16} />
          </button>
        </header>

        <div className="job-drawer-body">
          {detailQuery.isPending && !job ? <DrawerSkeleton /> : null}
          {detailQuery.isError && !job ? (
            <ErrorState
              title="任务详情加载失败。"
              message={describeApiError(detailQuery.error, 'retry')}
              onRetry={() => void detailQuery.refetch()}
            />
          ) : null}

          {job && meta ? (
            <>
              <section className="job-status-panel" aria-label="任务状态与重试">
                <div className="job-status-row">
                  <span className={`status-badge tone-${meta.tone}`} data-testid="job-status-badge">
                    {meta.label}
                  </span>
                  <span className="job-status-raw">{job.status}</span>
                  {job.can_retry ? <span className="task-retry-hint">可重试</span> : null}
                  <button
                    type="button"
                    className="btn btn-primary job-retry-btn"
                    onClick={() => void handleRetry()}
                    disabled={!job.can_retry || retrying}
                    title={job.can_retry ? '重新加入队列（A-19，重复调用幂等）' : retryDisabledHint(job)}
                    data-testid="job-retry-btn"
                  >
                    {retrying ? (
                      <span className="spinner" aria-hidden="true" />
                    ) : (
                      <RefreshIcon size={14} />
                    )}
                    {retrying ? '重试中…' : '重试任务'}
                  </button>
                </div>
                {!job.can_retry && !retryNotice ? (
                  <p className="job-retry-hint">{retryDisabledHint(job)}</p>
                ) : null}
                {retryNotice ? (
                  <p className={`task-retry-result tone-${retryNotice.tone}`} role="status">
                    {retryNotice.message}
                  </p>
                ) : null}
                {retryError ? (
                  <div className="dialog-error" role="alert">
                    <span>{retryError}</span>
                    <button
                      type="button"
                      className="btn btn-secondary btn-sm"
                      onClick={() => {
                        setRetryError(null);
                        void detailQuery.refetch();
                      }}
                    >
                      刷新任务
                    </button>
                  </div>
                ) : null}
                {(job.status === 'queued' || job.status === 'running') && detailQuery.isFetching ? (
                  <p className="job-polling-hint">正在刷新任务状态…</p>
                ) : null}
              </section>

              <section className="job-section" aria-label="任务字段">
                <h3 className="job-section-title">任务字段</h3>
                <dl className="job-fields">
                  {fields.map((field) => (
                    <div className="job-field" key={field.key} data-field={field.key}>
                      <dt>{field.label}</dt>
                      <dd>{field.value}</dd>
                    </div>
                  ))}
                </dl>
              </section>

              <section className="job-section" aria-label="任务统计">
                <h3 className="job-section-title">统计（stats）</h3>
                {statsEntries.length === 0 ? (
                  <p className="muted job-stats-empty">—</p>
                ) : (
                  <dl className="job-stats-grid">
                    {statsEntries.map(([key, value]) => (
                      <div className="job-stat" key={key}>
                        <dt>{key}</dt>
                        <dd>{typeof value === 'object' && value !== null ? JSON.stringify(value) : String(value)}</dd>
                      </div>
                    ))}
                  </dl>
                )}
              </section>
            </>
          ) : null}
        </div>
      </aside>
    </>
  );
}
