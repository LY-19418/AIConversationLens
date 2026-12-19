import { useEffect, useRef, useState } from 'react';
import { useLocation, useNavigate } from 'react-router-dom';
import { useQuery, useQueryClient } from '@tanstack/react-query';
import { ApiError } from '../../api/client';
import { describeApiError } from '../../api/errors';
import { fetchQuestions } from '../../api/questions';
import type { QuestionDetail, QuestionListItem, QuestionOccurrence } from '../../api/types';
import { useDebouncedValue } from '../../hooks/useDebouncedValue';
import { useQuestionDetail } from '../../hooks/useQuestions';
import { useRelinkOccurrence } from '../../hooks/useQuestionActions';
import { formatAbsoluteTime } from '../../lib/format';
import { useUiStore } from '../../store/ui';
import { Modal } from '../common/Modal';
import { CloseIcon, SearchIcon } from '../common/Icons';
import { Skeleton } from '../common/States';
import { PlatformBadge } from './PlatformBadge';

/** C-45 并入其他问题：由 store.relinkTarget 驱动；也承接 30019 错误 Toast 的“并入其他问题”。 */
export function RelinkDialogHost() {
  const target = useUiStore((state) => state.relinkTarget);
  const clearRelink = useUiStore((state) => state.clearRelink);
  const detailQuery = useQuestionDetail(target?.questionId ?? null);
  const detail = detailQuery.data;
  const occurrence = detail?.occurrences.find((item) => item.id === target?.occurrenceId);
  if (!target || !detail || !occurrence) return null;
  return (
    <RelinkDialog
      key={`${target.questionId}-${target.occurrenceId}`}
      detail={detail}
      occurrence={occurrence}
      onClose={clearRelink}
    />
  );
}

function CandidateSkeleton() {
  return (
    <div className="relink-skeleton" aria-hidden="true">
      {Array.from({ length: 3 }, (_, index) => (
        <div className="relink-skeleton-row" key={index}>
          <Skeleton width="18px" height={18} radius={9} />
          <div className="relink-skeleton-lines">
            <Skeleton width={`${64 - index * 8}%`} height={13} />
            <Skeleton width="44%" height={11} />
          </div>
        </div>
      ))}
    </div>
  );
}

function RelinkDialog({
  detail,
  occurrence,
  onClose,
}: {
  detail: QuestionDetail;
  occurrence: QuestionOccurrence;
  onClose: () => void;
}) {
  const queryClient = useQueryClient();
  const navigate = useNavigate();
  const location = useLocation();
  const showToast = useUiStore((state) => state.showToast);
  const [keyword, setKeyword] = useState('');
  const [selectedId, setSelectedId] = useState<number | null>(null);
  const [error, setError] = useState<{ code: number | null; message: string } | null>(null);
  const searchRef = useRef<HTMLInputElement | null>(null);
  const debouncedKeyword = useDebouncedValue(keyword.trim(), 300);
  const mutation = useRelinkOccurrence();
  const pending = mutation.isPending;

  const candidatesQuery = useQuery({
    queryKey: ['relink-candidates', debouncedKeyword, detail.id],
    queryFn: ({ signal }) =>
      fetchQuestions(
        {
          q: debouncedKeyword || undefined,
          sort: 'last_discussed_at',
          page_size: 20,
        },
        signal,
      ),
  });

  const candidates: QuestionListItem[] = (candidatesQuery.data?.items ?? []).filter(
    (item) => item.id !== detail.id,
  );
  const selected = selectedId !== null ? candidates.find((item) => item.id === selectedId) ?? null : null;

  // 搜索结果变化后已选项不在列表里时取消选中（FL-13 第 4 条）。
  useEffect(() => {
    if (!candidatesQuery.data || selectedId === null) return;
    const present = candidatesQuery.data.items.some(
      (item) => item.id === selectedId && item.id !== detail.id,
    );
    if (!present) setSelectedId(null);
  }, [candidatesQuery.data, selectedId, detail.id]);

  const requestClose = () => {
    if (pending) return;
    onClose();
  };

  const handleSubmit = () => {
    if (!selected || pending) return;
    const target = selected;
    setError(null);
    mutation.mutate(
      {
        questionId: detail.id,
        occurrenceId: occurrence.id,
        targetQuestionId: target.id,
      },
      {
        onSuccess: (data) => {
          onClose();
          if (data.already_linked) {
            showToast(`这条讨论已在《${target.title}》中。`);
          } else if (data.source_question_deleted) {
            showToast(`已并入《${target.title}》，原问题已没有讨论，已移除。`);
          } else {
            showToast(`已并入《${target.title}》`);
          }
          if (
            data.source_question_deleted &&
            location.pathname === `/questions/${detail.id}`
          ) {
            navigate('/');
          }
        },
        onError: (err) => {
          const code = err instanceof ApiError ? err.code : null;
          let message: string;
          if (code === 30019) message = '原问题已不存在，无法完成这次并入。';
          else if (code === 30001) message = '目标问题不存在，可能已被删除。';
          else if (code === 30016) message = '讨论已变化，请刷新后重试。';
          else if (code === 30002) message = '数据已被修改，请刷新后重试。';
          else message = describeApiError(err, 'relink');
          setError({ code, message });
        },
      },
    );
  };

  const refreshCandidates = () => {
    setError(null);
    void candidatesQuery.refetch();
  };

  const refreshAndClose = () => {
    onClose();
    void queryClient.invalidateQueries({ queryKey: ['questions'] });
    void queryClient.invalidateQueries({ queryKey: ['question', detail.id] });
    void queryClient.invalidateQueries({ queryKey: ['categories'] });
    void queryClient.invalidateQueries({ queryKey: ['overview'] });
  };

  const errorAction = (() => {
    if (!error) return null;
    if (error.code === 30001) {
      return (
        <button type="button" className="btn btn-secondary btn-sm" onClick={refreshCandidates}>
          刷新候选
        </button>
      );
    }
    if (error.code === 30016 || error.code === 30019 || error.code === 30002) {
      return (
        <button type="button" className="btn btn-secondary btn-sm" onClick={refreshAndClose}>
          刷新并关闭
        </button>
      );
    }
    return null;
  })();

  return (
    <Modal
      title="把这条讨论并入其他问题"
      size="md"
      onClose={pending ? undefined : requestClose}
      initialFocusRef={searchRef}
      className="relink-dialog"
      footer={
        <>
          <button type="button" className="btn btn-secondary" onClick={requestClose} disabled={pending}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-primary"
            onClick={handleSubmit}
            disabled={!selected || pending}
            data-testid="relink-confirm-btn"
          >
            {pending ? <span className="spinner" aria-hidden="true" /> : null}
            {pending ? '并入中…' : '并入'}
          </button>
        </>
      }
    >
      <div className="relink-context">
        <p className="relink-context-line">
          讨论：{occurrence.conversation_title}{' '}
          <PlatformBadge platform={occurrence.platform} compact /> ·{' '}
          {formatAbsoluteTime(occurrence.discussed_at)}
        </p>
        <p className="relink-context-note">
          只改变归属，不合并答案；目标问题的标题、摘要和目录保持不变，也不会追加这条讨论所在的目录。
        </p>
        {detail.occurrence_count === 1 ? (
          <p className="relink-warning">
            这是该问题唯一的讨论；并入后原问题会被移除，原始聊天记录不受影响。
          </p>
        ) : null}
      </div>

      {error ? (
        <div className="dialog-error" role="alert">
          <span>{error.message}</span>
          {errorAction}
        </div>
      ) : null}

      <div className="search-field relink-search">
        <SearchIcon size={16} />
        <input
          ref={searchRef}
          type="text"
          role="searchbox"
          value={keyword}
          placeholder="搜索问题标题"
          aria-label="搜索问题标题"
          onChange={(event) => setKeyword(event.target.value)}
        />
        {keyword ? (
          <button
            type="button"
            className="search-clear"
            aria-label="清空问题搜索"
            onClick={() => setKeyword('')}
          >
            <CloseIcon size={14} />
          </button>
        ) : null}
      </div>

      <div className="relink-list" role="radiogroup" aria-label="目标问题">
        {candidatesQuery.isPending ? <CandidateSkeleton /> : null}
        {candidatesQuery.isError ? (
          <div className="relink-state" role="alert">
            <p>候选加载失败。</p>
            <button type="button" className="btn btn-secondary btn-sm" onClick={refreshCandidates}>
              重试
            </button>
          </div>
        ) : null}
        {!candidatesQuery.isPending && !candidatesQuery.isError && candidates.length === 0 ? (
          <div className="relink-state">
            <p>没有匹配的问题。</p>
            <p className="muted">换个关键词，或先在问题列表里找到它。</p>
          </div>
        ) : null}
        {candidates.map((item) => {
          const isSelected = item.id === selectedId;
          return (
            <button
              type="button"
              key={item.id}
              role="radio"
              aria-checked={isSelected}
              className={`relink-row${isSelected ? ' is-selected' : ''}`}
              onClick={() => {
                setSelectedId(item.id);
                setError(null);
              }}
              data-candidate-id={item.id}
            >
              <span className="relink-radio" aria-hidden="true" />
              <span className="relink-row-main">
                <span className="relink-row-title" title={item.title}>
                  {item.title}
                </span>
                <span className="relink-row-meta">
                  {item.occurrence_count} 条讨论 · 最近 {formatAbsoluteTime(item.last_discussed_at)}
                </span>
                <span className="relink-row-platforms">
                  {item.source_platforms.map((platform) => (
                    <PlatformBadge key={platform} platform={platform} compact />
                  ))}
                </span>
              </span>
            </button>
          );
        })}
      </div>
    </Modal>
  );
}
