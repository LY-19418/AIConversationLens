import { useEffect, useMemo, useState } from 'react';
import { Link } from 'react-router-dom';
import { useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import type { CategoryNode, QuestionOccurrence } from '../../api/types';
import { useQuestionDetail } from '../../hooks/useQuestions';
import { useCategories } from '../../hooks/useCategories';
import { useDetachOccurrence, useResplitQuestion } from '../../hooks/useQuestionActions';
import { useUiStore } from '../../store/ui';
import {
  formatAbsoluteTime,
  formatCharCount,
  formatDateOnly,
  joinPlatforms,
} from '../../lib/format';
import { foldMarkdown } from '../../lib/markdown';
import { EmptyState, ErrorState, Skeleton } from '../common/States';
import {
  ArrowLeftIcon,
  CopyIcon,
  ExternalLinkIcon,
  FolderIcon,
  RefreshIcon,
  SearchIcon,
} from '../common/Icons';
import { MarkdownView } from './MarkdownView';
import { PlatformBadge } from './PlatformBadge';
import { TitleEditor } from './TitleEditor';
import { CategoryDialog } from './CategoryDialog';
import { ConfirmDialog } from './ConfirmDialog';

function PreviewSkeleton() {
  return (
    <div className="preview-skeleton" aria-hidden="true">
      <div className="preview-skeleton-head">
        <Skeleton width="38%" height={12} />
        <Skeleton width="72%" height={24} />
        <Skeleton width="58%" height={14} />
        <Skeleton width="44%" height={12} />
      </div>
      <div className="preview-skeleton-body">
        <Skeleton width="100%" height={52} />
        <Skeleton width="100%" height={120} />
        <Skeleton width="90%" height={14} />
        <Skeleton width="96%" height={14} />
        <Skeleton width="72%" height={14} />
      </div>
    </div>
  );
}

export interface QuestionPreviewProps {
  questionId: number | null;
  backTo: string;
}

export function QuestionPreview({ questionId, backTo }: QuestionPreviewProps) {
  const query = useQuestionDetail(questionId);
  const categoriesQuery = useCategories();
  const queryClient = useQueryClient();
  const showToast = useUiStore((state) => state.showToast);
  const showUndoToast = useUiStore((state) => state.showUndoToast);
  const requestRelink = useUiStore((state) => state.requestRelink);
  const resplitMutation = useResplitQuestion();
  const detachMutation = useDetachOccurrence();
  const [selectedOccurrenceId, setSelectedOccurrenceId] = useState<number | null>(null);
  const [expanded, setExpanded] = useState(false);
  const [linkCopied, setLinkCopied] = useState(false);
  const [answerCopied, setAnswerCopied] = useState(false);
  const [categoryOpen, setCategoryOpen] = useState(false);
  const [resplitOpen, setResplitOpen] = useState(false);
  const [resplitError, setResplitError] = useState<string | null>(null);
  const [detachTarget, setDetachTarget] = useState<QuestionOccurrence | null>(null);
  const [detachError, setDetachError] = useState<{ code: number | null; message: string } | null>(
    null,
  );

  const categoryNames = useMemo(() => {
    const map = new Map<number, string>();
    const walk = (nodes: CategoryNode[]) => {
      for (const node of nodes) {
        map.set(node.id, node.name);
        walk(node.children);
      }
    };
    walk(categoriesQuery.data?.tree ?? []);
    return map;
  }, [categoriesQuery.data]);

  useEffect(() => {
    setSelectedOccurrenceId(null);
    setExpanded(false);
    setCategoryOpen(false);
    setResplitOpen(false);
    setResplitError(null);
    setDetachTarget(null);
    setDetachError(null);
  }, [questionId]);

  const detail = query.data;
  const active = useMemo(() => {
    if (!detail) return undefined;
    return detail.occurrences.find((item) => item.id === selectedOccurrenceId) ?? detail.occurrences[0];
  }, [detail, selectedOccurrenceId]);

  const foldedAnswer = useMemo(() => foldMarkdown(active?.answer_preview ?? '', 600), [active?.answer_preview]);

  useEffect(() => {
    setExpanded(false);
    setAnswerCopied(false);
  }, [active?.id]);

  useEffect(() => {
    if (!linkCopied) return;
    const timer = window.setTimeout(() => setLinkCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [linkCopied]);

  useEffect(() => {
    if (!answerCopied) return;
    const timer = window.setTimeout(() => setAnswerCopied(false), 2000);
    return () => window.clearTimeout(timer);
  }, [answerCopied]);

  const errorCode = query.error instanceof ApiError ? query.error.code : null;

  if (questionId === null) {
    return (
      <div className="preview-empty">
        <EmptyState
          icon={<SearchIcon size={40} />}
          title="从左侧选择一个目录，再点一个问题"
          description="查看历史回答。"
        />
      </div>
    );
  }

  if (query.isPending) {
    return <PreviewSkeleton />;
  }

  if (query.isError) {
    if (errorCode === 30001) {
      return (
        <div className="preview-empty">
          <EmptyState
            icon={<SearchIcon size={40} />}
            title="问题不存在或已删除。"
            description="链接里的问题可能已随会话删除，可以回到列表继续浏览。"
            action={
              <Link className="btn btn-secondary" to={backTo}>
                回到全部问题
              </Link>
            }
          />
        </div>
      );
    }
    return (
      <div className="preview-empty">
        <ErrorState
          title="预览加载失败。"
          message={query.error instanceof Error ? query.error.message : undefined}
          onRetry={() => void query.refetch()}
        />
      </div>
    );
  }

  if (!detail || !active) {
    return (
      <div className="preview-empty">
        <ErrorState title="预览加载失败。" message="讨论记录为空。" onRetry={() => void query.refetch()} />
      </div>
    );
  }

  const platforms = Array.from(new Set(detail.occurrences.map((item) => item.platform)));
  const metaParts = [
    joinPlatforms(platforms),
    detail.first_discussed_at ? `首次 ${formatDateOnly(detail.first_discussed_at)}` : null,
    detail.last_discussed_at ? `最近 ${formatDateOnly(detail.last_discussed_at)}` : null,
    `讨论 ${detail.occurrence_count} 次`,
  ].filter(Boolean) as string[];

  const categoryBreadcrumb = (() => {
    const primary = detail.categories.find((item) => item.is_primary) ?? detail.categories[0];
    const pathIds = primary?.path.split('/').filter(Boolean).map(Number) ?? [];
    const resolved = pathIds
      .map((id) => categoryNames.get(id))
      .filter((name): name is string => Boolean(name));
    if (resolved.length > 0) return resolved.join(' / ');
    if (detail.categories.length > 0) {
      return [...detail.categories].sort((a, b) => a.level - b.level).map((item) => item.name).join(' / ');
    }
    return '未分类';
  })();

  const collapsible = foldedAnswer.folded;
  const collapsed = collapsible && !expanded;
  const hasAnswer = Boolean(active.answer_preview && active.answer_preview.trim());

  const copyLink = async () => {
    try {
      await navigator.clipboard.writeText(`${window.location.origin}/questions/${detail.id}`);
      setLinkCopied(true);
    } catch {
      setLinkCopied(false);
    }
  };

  const copyAnswer = async () => {
    try {
      await navigator.clipboard.writeText(active.answer_preview);
      setAnswerCopied(true);
    } catch {
      setAnswerCopied(false);
    }
  };

  const handleResplit = () => {
    if (resplitMutation.isPending) return;
    setResplitError(null);
    resplitMutation.mutate(
      { id: detail.id, body: {} },
      {
        onSuccess: (data) => {
          setResplitOpen(false);
          showToast(
            data.idempotent
              ? '该会话已有整理任务在进行中，完成后会自动刷新。'
              : '已开始重新整理，通常需要几十秒。',
          );
          void queryClient.invalidateQueries({ queryKey: ['overview'] });
        },
        onError: (error) => {
          setResplitError(describeApiError(error, 'resplit'));
          const code = error instanceof ApiError ? error.code : null;
          if (code === 30001 || code === 30008) {
            void queryClient.invalidateQueries({ queryKey: ['questions'] });
          }
        },
      },
    );
  };

  const openDetach = (occurrence: QuestionOccurrence) => {
    setDetachError(null);
    setDetachTarget(occurrence);
  };

  const handleDetach = () => {
    if (!detachTarget || detachMutation.isPending) return;
    const target = detachTarget;
    const originalTitle = detail.title;
    setDetachError(null);
    detachMutation.mutate(
      { questionId: detail.id, occurrenceId: target.id },
      {
        onSuccess: (data) => {
          setDetachTarget(null);
          setSelectedOccurrenceId(null);
          if (data.already_detached) {
            showToast('这条讨论已在独立问题中。', 'info');
          } else {
            showUndoToast({
              newQuestionId: data.new_question_id,
              occurrenceId: data.occurrence_id,
              originalQuestionId: detail.id,
              originalTitle,
            });
          }
        },
        onError: (error) => {
          const code = error instanceof ApiError ? error.code : null;
          setDetachError({ code, message: describeApiError(error, 'detach') });
          if (code === 30016 || code === 30001) {
            void queryClient.invalidateQueries({ queryKey: ['question', detail.id] });
            void queryClient.invalidateQueries({ queryKey: ['questions'] });
          }
        },
      },
    );
  };

  const refreshAfterDetachChange = () => {
    setDetachTarget(null);
    setDetachError(null);
    void queryClient.invalidateQueries({ queryKey: ['question', detail.id] });
    void queryClient.invalidateQueries({ queryKey: ['questions'] });
    void queryClient.invalidateQueries({ queryKey: ['categories'] });
    void queryClient.invalidateQueries({ queryKey: ['overview'] });
  };

  return (
    <article className="preview" aria-label="答案预览">
      <Link className="preview-back" to={backTo}>
        <ArrowLeftIcon size={16} />
        问题列表
      </Link>

      <header className="preview-header">
        <p className="preview-breadcrumb">{categoryBreadcrumb}</p>
        <TitleEditor detail={detail} />
        {detail.summary ? <p className="preview-summary">{detail.summary}</p> : null}
        <p className="preview-meta">{metaParts.join(' · ')}</p>
        <div className="preview-actions">
          {active.conversation_url ? (
            <a
              className="btn btn-secondary"
              href={active.conversation_url}
              target="_blank"
              rel="noopener noreferrer"
              title="在新窗口打开原会话"
            >
              <ExternalLinkIcon size={14} />
              打开原会话
            </a>
          ) : (
            <button
              type="button"
              className="btn btn-secondary"
              disabled
              title="该会话没有保存链接"
            >
              <ExternalLinkIcon size={14} />
              打开原会话
            </button>
          )}
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => setCategoryOpen(true)}
            data-testid="open-category-dialog"
          >
            <FolderIcon size={14} />
            改分类
          </button>
          <button
            type="button"
            className="btn btn-secondary"
            onClick={() => {
              setResplitError(null);
              setResplitOpen(true);
            }}
            data-testid="open-resplit-dialog"
          >
            <RefreshIcon size={14} />
            重新拆分
          </button>
          <button
            type="button"
            className="icon-btn"
            aria-label="复制问题链接"
            title={linkCopied ? '链接已复制' : '复制链接'}
            onClick={() => void copyLink()}
          >
            <CopyIcon size={16} />
          </button>
          {linkCopied ? <span className="inline-note">链接已复制</span> : null}
        </div>
      </header>

      <div className="preview-status-bars">
        {detail.display_status === 'needs_retry' ? (
          <div className="preview-status tone-danger">
            问题整理暂时没成功，稍后会自动重试；原始记录可以先浏览。
          </div>
        ) : null}
        {detail.display_status === 'processing' ? (
          <div className="preview-status tone-processing">正在整理这个问题，通常需要几十秒。</div>
        ) : null}
        {detail.display_status === 'incomplete' ? (
          <div className="preview-status tone-warning">该回答可能不完整（采集时尚未生成完）</div>
        ) : null}
      </div>

      <section className="occurrences" aria-label="讨论记录">
        <div className="section-head">
          <h2 className="section-title">讨论记录 {detail.occurrence_count}</h2>
          <span className="section-hint">按时间倒序</span>
        </div>
        <div className="occurrence-list">
          {detail.occurrences.map((occurrence) => {
            const isActive = occurrence.id === active.id;
            const canDetach = Boolean(occurrence.merged_at) && occurrence.can_detach;
            const detachTitle = canDetach
              ? '把这条讨论移出为独立问题'
              : !occurrence.merged_at
                ? '只有被自动归并的讨论可以移出'
                : '当前问题只有这一条讨论，不能移出';
            return (
              <div
                key={occurrence.id}
                className={`occurrence-row${isActive ? ' is-active' : ''}`}
              >
                <button
                  type="button"
                  className="occurrence-main"
                  aria-current={isActive ? 'true' : undefined}
                  onClick={() => setSelectedOccurrenceId(occurrence.id)}
                >
                  <span className="occurrence-line-one">
                    <span className="occurrence-title">{occurrence.conversation_title}</span>
                    {occurrence.merged_at ? (
                      <span
                        className="merged-tag"
                        title="这条讨论是在其他会话中提出的同一问题，已自动归并到这里"
                      >
                        ⇄ 已归并
                      </span>
                    ) : null}
                  </span>
                  <span className="occurrence-line-two">
                    <PlatformBadge platform={occurrence.platform} compact />
                    <span className="dot" aria-hidden="true">·</span>
                    <span className="occurrence-time">{formatAbsoluteTime(occurrence.discussed_at)}</span>
                  </span>
                </button>
                <span className="occurrence-actions">
                  <button
                    type="button"
                    className="occ-action"
                    disabled={!canDetach || detachMutation.isPending}
                    title={detachTitle}
                    onClick={() => openDetach(occurrence)}
                    data-testid={`detach-btn-${occurrence.id}`}
                  >
                    移出
                  </button>
                  <button
                    type="button"
                    className="occ-action"
                    title="把这条讨论并入其他已存在问题"
                    onClick={() => requestRelink(detail.id, occurrence.id)}
                    data-testid={`relink-btn-${occurrence.id}`}
                  >
                    并入
                  </button>
                </span>
              </div>
            );
          })}
        </div>
      </section>

      <div className="representative-bar">
        <span className="representative-label">代表回答</span>
        <PlatformBadge platform={active.platform} compact />
        <span className="dot" aria-hidden="true">·</span>
        <span className="representative-source">会话「{active.conversation_title}」</span>
      </div>

      <div className="preview-body">
        <section className="content-section">
          <h2 className="content-title">原始提问</h2>
          <blockquote className="question-quote">{active.question_content}</blockquote>
        </section>

        <section className="content-section">
          <div className="content-head">
            <h2 className="content-title">AI 回答</h2>
            <div className="content-tools">
              {hasAnswer ? (
                <>
                  <span className="char-count">{formatCharCount(active.answer_preview_char_count)}</span>
                  <button
                    type="button"
                    className="btn btn-ghost btn-sm"
                    onClick={() => void copyAnswer()}
                  >
                    <CopyIcon size={14} />
                    {answerCopied ? '已复制' : '复制'}
                  </button>
                </>
              ) : null}
            </div>
          </div>

          {detail.display_status === 'processing' ? (
            <div className="answer-processing">
              <Skeleton width="92%" height={14} />
              <Skeleton width="84%" height={14} />
              <Skeleton width="64%" height={14} />
              <p>回答整理中…</p>
            </div>
          ) : hasAnswer ? (
            <>
              <div className={`answer-collapse${collapsed ? ' is-collapsed' : ''}`}>
                <MarkdownView markdown={expanded ? active.answer_preview : foldedAnswer.text} />
              </div>
              {collapsible ? (
                <button
                  type="button"
                  className="btn btn-ghost expand-btn"
                  aria-expanded={expanded}
                  onClick={() => setExpanded((value) => !value)}
                >
                  {expanded ? '收起' : `展开全文（约 ${active.answer_preview_char_count} 字）`}
                </button>
              ) : null}
            </>
          ) : (
            <div className="answer-empty">
              {active.answer_status === 'missing'
                ? '这次讨论没有保存到 AI 回答（原会话可能尚未生成完成）。'
                : '这条讨论的回答内容为空，可以打开原会话查看。'}
            </div>
          )}
        </section>
      </div>

      <footer className="preview-footer">
        来源 {joinPlatforms([active.platform])} · 会话「{active.conversation_title}」 · 讨论时间{' '}
        {formatAbsoluteTime(active.discussed_at)}
      </footer>

      {categoryOpen ? (
        <CategoryDialog detail={detail} onClose={() => setCategoryOpen(false)} />
      ) : null}

      {resplitOpen ? (
        <ConfirmDialog
          title="重新拆分这个会话？"
          confirmLabel="开始重新拆分"
          pendingLabel="提交中…"
          pending={resplitMutation.isPending}
          error={resplitError}
          onCancel={() => {
            if (resplitMutation.isPending) return;
            setResplitOpen(false);
            setResplitError(null);
          }}
          onConfirm={handleResplit}
          testId="resplit-dialog"
        >
          <p>将重新整理该会话的问题。你手动改过标题或分类的问题会保留。</p>
          <p className="dialog-note">当前问题：{detail.title}</p>
        </ConfirmDialog>
      ) : null}

      {detachTarget ? (
        <ConfirmDialog
          title="移出这条讨论？"
          confirmLabel="移出该问题"
          pendingLabel="移出中…"
          pending={detachMutation.isPending}
          error={detachError?.message ?? null}
          errorAction={
            detachError && (detachError.code === 30016 || detachError.code === 30001) ? (
              <button
                type="button"
                className="btn btn-secondary btn-sm"
                onClick={refreshAfterDetachChange}
              >
                刷新
              </button>
            ) : null
          }
          onCancel={() => {
            if (detachMutation.isPending) return;
            setDetachTarget(null);
            setDetachError(null);
          }}
          onConfirm={handleDetach}
          testId="detach-dialog"
        >
          <p>将新建一个独立问题，原始聊天记录不受影响。</p>
          <p className="dialog-note">
            讨论：{detachTarget.conversation_title} · {formatAbsoluteTime(detachTarget.discussed_at)}
          </p>
          <p className="dialog-note">新问题会继承当前标题、摘要和目录。</p>
        </ConfirmDialog>
      ) : null}
    </article>
  );
}
